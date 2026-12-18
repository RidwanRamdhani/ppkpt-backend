package decision

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/analysis"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/review"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
	"github.com/jackc/pgx/v5"
)

// DecisionEvidence adalah metadata berkas BAI/lampiran pada proyeksi Pejabat.
// Object key (stored_name) tidak pernah dikirim ke klien; unduhan lewat
// endpoint terotorisasi.
type DecisionEvidence struct {
	ID           int64     `json:"id"`
	Category     string    `json:"category"`
	OriginalName string    `json:"original_name"`
	MimeType     string    `json:"mime_type"`
	SizeBytes    int64     `json:"size_bytes"`
	UploadedAt   time.Time `json:"uploaded_at"`
}

// DecisionReview adalah ringkasan hasil penelaahan untuk Pejabat (#21).
type DecisionReview struct {
	Result      string `json:"result"`
	ResultLabel string `json:"result_label"`
	Note        string `json:"note"`
}

// DecisionView adalah proyeksi terbatas untuk Pejabat (FR-38,
// OfficialViewPresenter): ringkasan kasus, hasil penelaahan, analisis per
// terlapor (nama + kategori saja, R21), kesimpulan, rekomendasi, keputusan
// (bila sudah ada), dan daftar BAI/lampiran. Tidak memuat identitas pelapor,
// korban, maupun saksi.
type DecisionView struct {
	ID             int64                   `json:"id"`
	CaseNumber     string                  `json:"case_number"`
	Channel        string                  `json:"channel"`
	Status         string                  `json:"status"`
	ViolationTypes []string                `json:"violation_types"`
	CreatedAt      time.Time               `json:"created_at"`
	SubmittedAt    *time.Time              `json:"submitted_at"`
	AssignedTo     *MemberRef              `json:"assigned_to"`
	Review         *DecisionReview         `json:"review"`
	Analyses       []analysis.AnalysisView `json:"analyses"`
	Conclusion     ConclusionView          `json:"conclusion"`
	Decision       *DecisionResult         `json:"decision"`
	Evidences      []DecisionEvidence      `json:"evidences"`
}

const decisionViewSQL = `
SELECT r.id, r.case_number, r.channel, r.status, r.created_at,
       r.assigned_to, u.name, c.submitted_at,
       COALESCE((
           SELECT array_agg(rv.violation_id ORDER BY rv.violation_id)
           FROM report_violations rv
           WHERE rv.report_id = r.id
       ), '{}'::text[]) AS violation_types
FROM reports r
LEFT JOIN users u ON u.id = r.assigned_to
JOIN conclusions c ON c.report_id = r.id
WHERE r.id = $1`

const decisionEvidenceSQL = `
SELECT id, category, original_name, mime_type, size_bytes, uploaded_at
FROM evidences
WHERE report_id = $1 AND category IN ('BAI', 'LAMPIRAN')
ORDER BY id`

// ViewDecision mengembalikan proyeksi kasus untuk Pejabat yang akan memutuskan
// atau meninjau riwayat keputusan.
//
// Sejak revisi #21/R21 ringkasan tetap terbuka read-only setelah keputusan:
// status REKOMENDASI, KEPUTUSAN, PEMANTAUAN (legasi), dan SELESAI diizinkan.
// Kasus yang belum diajukan tetap ditolak 403 (sama seperti GET detail kasus
// untuk Pejabat).
func (s *Service) ViewDecision(
	ctx context.Context,
	actor Actor,
	reportID int64,
	ip string,
) (*DecisionView, error) {
	if actor.Role != auth.RolePejabat {
		return nil, httpx.ErrForbidden()
	}

	info, err := s.loadCase(ctx, s.pool, reportID)
	if err != nil {
		return nil, err
	}
	if !conclusionSubmitted(info) {
		return nil, httpx.ErrForbidden()
	}
	switch workflow.Status(info.status) {
	case workflow.Rekomendasi, workflow.Keputusan, workflow.Pemantauan, workflow.Selesai:
	default:
		return nil, httpx.ErrConflict("Kasus tidak berada pada tahap yang dapat ditinjau.")
	}

	view, err := s.loadDecisionView(ctx, reportID)
	if err != nil {
		return nil, err
	}

	s.logViewed(ctx, actor, reportID, ip)
	return view, nil
}

func (s *Service) loadDecisionView(ctx context.Context, reportID int64) (*DecisionView, error) {
	var (
		view           DecisionView
		assignedID     *int64
		assignedName   *string
		violationTypes []string
	)
	err := s.pool.QueryRow(ctx, decisionViewSQL, reportID).Scan(
		&view.ID,
		&view.CaseNumber,
		&view.Channel,
		&view.Status,
		&view.CreatedAt,
		&assignedID,
		&assignedName,
		&view.SubmittedAt,
		&violationTypes,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.ErrNotFound()
	}
	if err != nil {
		return nil, fmt.Errorf("decision: baca proyeksi keputusan: %w", err)
	}
	view.ViolationTypes = nonNilStrings(violationTypes)
	view.AssignedTo = memberRef(assignedID, assignedName)

	conclusion, err := loadConclusion(ctx, s.pool, reportID)
	if err != nil {
		return nil, err
	}
	view.Conclusion = conclusion

	reviewSummary, err := s.loadDecisionReview(ctx, reportID)
	if err != nil {
		return nil, err
	}
	view.Review = reviewSummary

	analyses, err := analysis.LoadViews(ctx, s.pool, reportID)
	if err != nil {
		return nil, err
	}
	view.Analyses = analyses

	decision, err := s.loadDecisionOptional(ctx, reportID)
	if err != nil {
		return nil, err
	}
	if decision != nil {
		decision.Status = view.Status
	}
	view.Decision = decision

	evidences, err := s.loadDecisionEvidences(ctx, reportID)
	if err != nil {
		return nil, err
	}
	view.Evidences = evidences
	return &view, nil
}

const decisionReviewSQL = `
SELECT COALESCE(result, ''), COALESCE(victim_identified, ''),
       COALESCE(witness_identified, ''), COALESCE(initial_evidence_note, '')
FROM review_notes
WHERE report_id = $1`

func (s *Service) loadDecisionReview(ctx context.Context, reportID int64) (*DecisionReview, error) {
	var result, victim, witness, evidence string
	err := s.pool.QueryRow(ctx, decisionReviewSQL, reportID).Scan(&result, &victim, &witness, &evidence)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("decision: baca ringkasan penelaahan: %w", err)
	}
	parts := make([]string, 0, 3)
	for _, part := range []string{victim, witness, evidence} {
		if strings.TrimSpace(part) != "" {
			parts = append(parts, part)
		}
	}
	return &DecisionReview{
		Result:      result,
		ResultLabel: review.ResultLabel(result),
		Note:        strings.Join(parts, "\n"),
	}, nil
}

func (s *Service) loadDecisionOptional(ctx context.Context, reportID int64) (*DecisionResult, error) {
	var (
		view      DecisionResult
		decidedAt time.Time
	)
	err := s.pool.QueryRow(ctx, decisionSQL, reportID).Scan(
		&view.ID,
		&view.DecisionType,
		&view.SanctionDetail,
		&decidedAt,
		&view.Official.ID,
		&view.Official.Name,
		&view.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("decision: baca keputusan: %w", err)
	}
	view.DecidedAt = decidedAt.In(deadline.Jakarta).Format(dateLayout)
	return &view, nil
}

func (s *Service) loadDecisionEvidences(ctx context.Context, reportID int64) ([]DecisionEvidence, error) {
	rows, err := s.pool.Query(ctx, decisionEvidenceSQL, reportID)
	if err != nil {
		return nil, fmt.Errorf("decision: baca berkas kasus: %w", err)
	}
	defer rows.Close()

	items := make([]DecisionEvidence, 0, 4)
	for rows.Next() {
		var item DecisionEvidence
		if err := rows.Scan(
			&item.ID,
			&item.Category,
			&item.OriginalName,
			&item.MimeType,
			&item.SizeBytes,
			&item.UploadedAt,
		); err != nil {
			return nil, fmt.Errorf("decision: baca berkas kasus: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("decision: iterasi berkas kasus: %w", err)
	}
	return items, nil
}

// memberRef membangun pointer MemberRef hanya bila kedua kolom terisi.
func memberRef(id *int64, name *string) *MemberRef {
	if id == nil || name == nil {
		return nil
	}
	return &MemberRef{ID: *id, Name: *name}
}

// nonNilStrings memastikan slice selalu dapat di-serialisasi sebagai [] dan
// tidak pernah null.
func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
