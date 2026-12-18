// Package master menyediakan endpoint baca untuk paket master regulasi
// (schema ppkpt_master). Paket ini sengaja read-only: versi regulasi yang sudah
// dipakai tidak boleh diubah; perubahan dilakukan dengan membuat versi baru
// ber-ID baru lewat migrasi.
package master

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Regulation adalah satu regulasi beserta versinya.
type Regulation struct {
	ID             string     `json:"id"`
	Number         string     `json:"number"`
	Title          string     `json:"title"`
	SourceURL      string     `json:"source_url"`
	SourceStatus   string     `json:"source_status"`
	IssuedOn       *time.Time `json:"issued_on"`
	ApprovedForUse bool       `json:"approved_for_use"`
	Versions       []Version  `json:"versions"`
}

// Version adalah satu versi regulasi. review_status PENDING_LEGAL_APPROVAL
// berarti belum boleh dipakai di kasus nyata.
type Version struct {
	ID            string     `json:"id"`
	RegulationID  string     `json:"regulation_id"`
	EffectiveFrom *time.Time `json:"effective_from"`
	EffectiveTo   *time.Time `json:"effective_to"`
	ReviewStatus  string     `json:"review_status"`
	DocumentSHA   string     `json:"document_sha256,omitempty"`
}

// Clause adalah pasal pada master.
type Clause struct {
	ID      string `json:"id"`
	Locator string `json:"locator"`
	Summary string `json:"summary"`
	Kind    string `json:"kind"`
}

// Violation adalah jenis kekerasan pada master (6 jenis, tertaut ke pasal PM55).
// Konteks regulasi (R14/#1) disertakan agar frontend dapat menampilkan
// landasan hukum tanpa request tambahan.
type Violation struct {
	ID                     string `json:"id"`
	Label                  string `json:"label"`
	Description            string `json:"description"`
	RequiresPowerImbalance bool   `json:"requires_power_imbalance"`
	Clause                 Clause `json:"clause"`
	RegulationID           string `json:"regulation_id"`
	RegulationNumber       string `json:"regulation_number"`
	RegulationTitle        string `json:"regulation_title"`
	VersionID              string `json:"version_id"`
	ReviewStatus           string `json:"review_status"`
}

// EthicsViolation adalah unsur pelanggaran jalur Kode Etik pada master.
type EthicsViolation struct {
	ID               string `json:"id"`
	EthicsLevel      string `json:"ethics_level"`
	Label            string `json:"label"`
	Track            string `json:"track"`
	Clause           Clause `json:"clause"`
	RegulationID     string `json:"regulation_id"`
	RegulationNumber string `json:"regulation_number"`
	RegulationTitle  string `json:"regulation_title"`
	VersionID        string `json:"version_id"`
	ReviewStatus     string `json:"review_status"`
}

// Factor adalah faktor meringankan/ memberatkan.
type Factor struct {
	ID               string `json:"id"`
	Kind             string `json:"kind"`
	Label            string `json:"label"`
	EvidenceRequired bool   `json:"evidence_required"`
	Clause           Clause `json:"clause"`
}

// Sanction adalah alternatif sanksi, dipisah per jalur (PPKPT/KODE_ETIK).
type Sanction struct {
	ID        string `json:"id"`
	ActorRole string `json:"actor_role"`
	Level     string `json:"level"`
	Label     string `json:"label"`
	Authority string `json:"authority"`
	Track     string `json:"track"`
	Clause    Clause `json:"clause"`
}

// Followup adalah pilihan tindak lanjut hasil (terbukti/tidak terbukti).
type Followup struct {
	ID      string `json:"id"`
	Outcome string `json:"outcome"`
	Label   string `json:"label"`
	Clause  Clause `json:"clause"`
}

// Service membaca schema ppkpt_master.
type Service struct {
	pool *pgxpool.Pool
}

// NewService membuat Service master.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

var actorRolePattern = regexp.MustCompile(`^[A-Z_]{2,30}$`)

// Regulations mengembalikan regulasi beserta seluruh versinya.
func (s *Service) Regulations(ctx context.Context) ([]Regulation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, COALESCE(number, ''), COALESCE(title, ''), COALESCE(source_url, ''),
		       COALESCE(source_status, ''), issued_on, COALESCE(approved_for_use, FALSE)
		FROM ppkpt_master.regulations
		ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("master: baca regulasi: %w", err)
	}
	defer rows.Close()

	items := make([]Regulation, 0, 8)
	index := make(map[string]int, 8)
	for rows.Next() {
		var item Regulation
		if err := rows.Scan(
			&item.ID, &item.Number, &item.Title, &item.SourceURL,
			&item.SourceStatus, &item.IssuedOn, &item.ApprovedForUse,
		); err != nil {
			return nil, fmt.Errorf("master: baca regulasi: %w", err)
		}
		item.Versions = []Version{}
		index[item.ID] = len(items)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("master: iterasi regulasi: %w", err)
	}
	rows.Close()

	versionRows, err := s.pool.Query(ctx, `
		SELECT id, regulation_id, effective_from, effective_to,
		       COALESCE(review_status, ''), COALESCE(document_sha256, '')
		FROM ppkpt_master.versions
		ORDER BY regulation_id, id`)
	if err != nil {
		return nil, fmt.Errorf("master: baca versi: %w", err)
	}
	defer versionRows.Close()

	for versionRows.Next() {
		var item Version
		if err := versionRows.Scan(
			&item.ID, &item.RegulationID, &item.EffectiveFrom, &item.EffectiveTo,
			&item.ReviewStatus, &item.DocumentSHA,
		); err != nil {
			return nil, fmt.Errorf("master: baca versi: %w", err)
		}
		if pos, ok := index[item.RegulationID]; ok {
			items[pos].Versions = append(items[pos].Versions, item)
		}
	}
	if err := versionRows.Err(); err != nil {
		return nil, fmt.Errorf("master: iterasi versi: %w", err)
	}
	return items, nil
}

// Violations mengembalikan 6 jenis kekerasan master beserta pasal dan konteks
// regulasinya (R14/#1).
func (s *Service) Violations(ctx context.Context) ([]Violation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT v.id, COALESCE(v.label, ''),
		       COALESCE(v.requires_power_imbalance, FALSE),
		       c.id, COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, ''),
		       COALESCE(r.id, ''), COALESCE(r.number, ''), COALESCE(r.title, ''),
		       COALESCE(ver.id, ''), COALESCE(ver.review_status, '')
		FROM ppkpt_master.violations v
		JOIN ppkpt_master.clauses c ON c.id = v.clause_id
		JOIN ppkpt_master.versions ver ON ver.id = c.version_id
		JOIN ppkpt_master.regulations r ON r.id = ver.regulation_id
		ORDER BY v.id`)
	if err != nil {
		return nil, fmt.Errorf("master: baca jenis kekerasan: %w", err)
	}
	defer rows.Close()

	items := make([]Violation, 0, 6)
	for rows.Next() {
		var item Violation
		if err := rows.Scan(
			&item.ID, &item.Label, &item.RequiresPowerImbalance,
			&item.Clause.ID, &item.Clause.Locator, &item.Clause.Summary, &item.Clause.Kind,
			&item.RegulationID, &item.RegulationNumber, &item.RegulationTitle,
			&item.VersionID, &item.ReviewStatus,
		); err != nil {
			return nil, fmt.Errorf("master: baca jenis kekerasan: %w", err)
		}
		item.Description = item.Clause.Summary
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("master: iterasi jenis kekerasan: %w", err)
	}
	return items, nil
}

// PublicLegalBasis adalah landasan hukum ramping untuk form portal (#1).
type PublicLegalBasis struct {
	Regulation   string `json:"regulation"`
	Number       string `json:"number"`
	Locator      string `json:"locator"`
	Summary      string `json:"summary"`
	VersionID    string `json:"version_id"`
	ReviewStatus string `json:"review_status"`
}

// PublicViolation adalah proyeksi jenis dugaan untuk form publik (R14).
// Tanpa field internal (source_status, document_sha256) dan memuat
// review_status agar FE dapat menampilkan badge persetujuan unit hukum.
type PublicViolation struct {
	ID          string           `json:"id"`
	Label       string           `json:"label"`
	Description string           `json:"description"`
	LegalBasis  PublicLegalBasis `json:"legal_basis"`
}

// PublicViolations mengembalikan katalog publik jenis dugaan kekerasan.
func (s *Service) PublicViolations(ctx context.Context) ([]PublicViolation, error) {
	violations, err := s.Violations(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]PublicViolation, 0, len(violations))
	for _, v := range violations {
		items = append(items, PublicViolation{
			ID:          v.ID,
			Label:       v.Label,
			Description: v.Description,
			LegalBasis: PublicLegalBasis{
				Regulation:   v.RegulationTitle,
				Number:       v.RegulationNumber,
				Locator:      v.Clause.Locator,
				Summary:      v.Clause.Summary,
				VersionID:    v.VersionID,
				ReviewStatus: v.ReviewStatus,
			},
		})
	}
	return items, nil
}

// EthicsViolations mengembalikan unsur pelanggaran jalur Kode Etik beserta
// pasal dan konteks regulasinya (dipakai wizard analisis Fase 3).
func (s *Service) EthicsViolations(ctx context.Context) ([]EthicsViolation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, COALESCE(e.ethics_level, ''), COALESCE(e.label, ''), COALESCE(e.track, ''),
		       c.id, COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, ''),
		       r.id, COALESCE(r.number, ''), COALESCE(r.title, ''),
		       ver.id, COALESCE(ver.review_status, '')
		FROM ppkpt_master.ethics_violations e
		JOIN ppkpt_master.clauses c ON c.id = e.clause_id
		JOIN ppkpt_master.versions ver ON ver.id = c.version_id
		JOIN ppkpt_master.regulations r ON r.id = ver.regulation_id
		ORDER BY e.id`)
	if err != nil {
		return nil, fmt.Errorf("master: baca unsur kode etik: %w", err)
	}
	defer rows.Close()

	items := make([]EthicsViolation, 0, 8)
	for rows.Next() {
		var item EthicsViolation
		if err := rows.Scan(
			&item.ID, &item.EthicsLevel, &item.Label, &item.Track,
			&item.Clause.ID, &item.Clause.Locator, &item.Clause.Summary, &item.Clause.Kind,
			&item.RegulationID, &item.RegulationNumber, &item.RegulationTitle,
			&item.VersionID, &item.ReviewStatus,
		); err != nil {
			return nil, fmt.Errorf("master: baca unsur kode etik: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("master: iterasi unsur kode etik: %w", err)
	}
	return items, nil
}

// Factors mengembalikan faktor meringankan/ memberatkan. kind boleh kosong.
func (s *Service) Factors(ctx context.Context, kind string) ([]Factor, error) {
	kind = strings.ToUpper(strings.TrimSpace(kind))
	if kind != "" && kind != "MITIGATING" && kind != "AGGRAVATING" {
		appErr := httpx.ErrValidation("Parameter kind tidak valid.")
		appErr.Fields = map[string]string{"kind": "Gunakan MITIGATING atau AGGRAVATING."}
		return nil, appErr
	}

	query := `
		SELECT f.id, COALESCE(f.kind, ''), COALESCE(f.label, ''), COALESCE(f.evidence_required, FALSE),
		       c.id, COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, '')
		FROM ppkpt_master.factors f
		JOIN ppkpt_master.clauses c ON c.id = f.clause_id`
	args := []any{}
	if kind != "" {
		query += ` WHERE f.kind = $1`
		args = append(args, kind)
	}
	query += ` ORDER BY f.id`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("master: baca faktor: %w", err)
	}
	defer rows.Close()

	items := make([]Factor, 0, 16)
	for rows.Next() {
		var item Factor
		if err := rows.Scan(
			&item.ID, &item.Kind, &item.Label, &item.EvidenceRequired,
			&item.Clause.ID, &item.Clause.Locator, &item.Clause.Summary, &item.Clause.Kind,
		); err != nil {
			return nil, fmt.Errorf("master: baca faktor: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("master: iterasi faktor: %w", err)
	}
	return items, nil
}

// Sanctions mengembalikan alternatif sanksi dengan filter opsional. Jalur
// KODE_ETIK dan PPKPT tidak boleh digabung oleh pemanggil.
func (s *Service) Sanctions(ctx context.Context, actorRole, track, level string) ([]Sanction, error) {
	actorRole = strings.ToUpper(strings.TrimSpace(actorRole))
	track = strings.ToUpper(strings.TrimSpace(track))
	level = strings.ToUpper(strings.TrimSpace(level))

	fields := map[string]string{}
	if actorRole != "" && !actorRolePattern.MatchString(actorRole) {
		fields["actor_role"] = "Format actor_role tidak valid."
	}
	if track != "" && track != "PPKPT" && track != "KODE_ETIK" {
		fields["track"] = "Track harus PPKPT atau KODE_ETIK."
	}
	if level != "" && level != "RINGAN" && level != "SEDANG" && level != "BERAT" {
		fields["level"] = "Level harus RINGAN, SEDANG, atau BERAT."
	}
	if len(fields) > 0 {
		appErr := httpx.ErrValidation("Parameter sanksi tidak valid.")
		appErr.Fields = fields
		return nil, appErr
	}

	query := `
		SELECT s.id, COALESCE(s.actor_role, ''), COALESCE(s.level, ''), COALESCE(s.label, ''),
		       COALESCE(s.authority, ''), COALESCE(s.track, ''),
		       c.id, COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, '')
		FROM ppkpt_master.sanctions s
		JOIN ppkpt_master.clauses c ON c.id = s.clause_id`
	args := []any{}
	where := []string{}
	add := func(column, value string) {
		args = append(args, value)
		where = append(where, fmt.Sprintf("%s = $%d", column, len(args)))
	}
	if actorRole != "" {
		add("s.actor_role", actorRole)
	}
	if track != "" {
		add("s.track", track)
	}
	if level != "" {
		add("s.level", level)
	}
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY s.id"

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("master: baca sanksi: %w", err)
	}
	defer rows.Close()

	items := make([]Sanction, 0, 16)
	for rows.Next() {
		var item Sanction
		if err := rows.Scan(
			&item.ID, &item.ActorRole, &item.Level, &item.Label, &item.Authority, &item.Track,
			&item.Clause.ID, &item.Clause.Locator, &item.Clause.Summary, &item.Clause.Kind,
		); err != nil {
			return nil, fmt.Errorf("master: baca sanksi: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("master: iterasi sanksi: %w", err)
	}
	return items, nil
}

// Followups mengembalikan pilihan tindak lanjut. outcome boleh kosong.
func (s *Service) Followups(ctx context.Context, outcome string) ([]Followup, error) {
	outcome = strings.ToUpper(strings.TrimSpace(outcome))
	if outcome != "" && outcome != "TERBUKTI" && outcome != "TIDAK_TERBUKTI" {
		appErr := httpx.ErrValidation("Parameter outcome tidak valid.")
		appErr.Fields = map[string]string{"outcome": "Gunakan TERBUKTI atau TIDAK_TERBUKTI."}
		return nil, appErr
	}

	query := `
		SELECT f.id, COALESCE(f.outcome, ''), COALESCE(f.label, ''),
		       c.id, COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, '')
		FROM ppkpt_master.followups f
		JOIN ppkpt_master.clauses c ON c.id = f.clause_id`
	args := []any{}
	if outcome != "" {
		query += ` WHERE f.outcome = $1`
		args = append(args, outcome)
	}
	query += ` ORDER BY f.id`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("master: baca tindak lanjut: %w", err)
	}
	defer rows.Close()

	items := make([]Followup, 0, 8)
	for rows.Next() {
		var item Followup
		if err := rows.Scan(
			&item.ID, &item.Outcome, &item.Label,
			&item.Clause.ID, &item.Clause.Locator, &item.Clause.Summary, &item.Clause.Kind,
		); err != nil {
			return nil, fmt.Errorf("master: baca tindak lanjut: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("master: iterasi tindak lanjut: %w", err)
	}
	return items, nil
}
