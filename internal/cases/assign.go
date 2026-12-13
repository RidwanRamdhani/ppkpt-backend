package cases

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/db"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
	"github.com/jackc/pgx/v5"
)

const (
	maxAssignNoteRunes = 1000
	dueDateLayout      = "2006-01-02"
)

// AssignInput adalah isi POST /api/cases/{id}/assign.
//
// Sejak tenggat diatur per kasus, admin wajib mengirim tanggal tenggat
// penelaahan dan pemeriksaan saat menugaskan. Tanggal memakai format
// YYYY-MM-DD dan disimpan sebagai akhir hari WIB.
type AssignInput struct {
	UserID      int64  `json:"user_id"`
	Note        string `json:"note"`
	ReviewDueAt string `json:"review_due_at"`
	ExamDueAt   string `json:"exam_due_at"`
}

// AssignResult adalah respons POST /api/cases/{id}/assign.
type AssignResult struct {
	AssignedTo  Assignee  `json:"assigned_to"`
	AssignedAt  time.Time `json:"assigned_at"`
	ReviewDueAt time.Time `json:"review_due_at"`
	ExamDueAt   time.Time `json:"exam_due_at"`
}

// AssignmentView adalah satu baris riwayat penugasan.
type AssignmentView struct {
	ID         int64     `json:"id"`
	AssignedTo Assignee  `json:"assigned_to"`
	AssignedBy Assignee  `json:"assigned_by"`
	Note       string    `json:"note"`
	AssignedAt time.Time `json:"assigned_at"`
}

// AssignmentList adalah respons GET /api/cases/{id}/assignments.
type AssignmentList struct {
	Items []AssignmentView `json:"items"`
}

// Assign menetapkan seorang petugas Satgas sebagai penanggung jawab kasus
// sekaligus menyimpan tenggat per kasus untuk tahap penelaahan dan pemeriksaan.
//
// Sejak revisi #8 (R2) hanya role ADMIN yang boleh menugaskan; self-assign oleh
// Satgas sudah dihapus. Sejak R9 tidak ada durasi tenggat global: admin memilih
// tanggalnya di sini. Penugasan menulis riwayat case_assignments dan
// memperbarui reports.assigned_to/review_due_at/exam_due_at dalam satu
// transaksi bersama audit, sehingga tidak mungkin ada penugasan tanpa jejak.
func (s *Service) Assign(
	ctx context.Context,
	actor Actor,
	reportID int64,
	input AssignInput,
	ip string,
) (AssignResult, error) {
	if actor.Role != auth.RoleAdmin {
		return AssignResult{}, httpx.ErrForbidden()
	}
	if input.UserID <= 0 {
		appErr := httpx.ErrValidation("Petugas yang dipilih tidak valid.")
		appErr.Fields = map[string]string{"user_id": "Pilih petugas Satgas yang aktif."}
		return AssignResult{}, appErr
	}
	note := strings.TrimSpace(input.Note)
	if utf8.RuneCountInString(note) > maxAssignNoteRunes {
		appErr := httpx.ErrValidation("Catatan penugasan terlalu panjang.")
		appErr.Fields = map[string]string{"note": "Maksimal 1000 karakter."}
		return AssignResult{}, appErr
	}

	fields := make(map[string]string)
	reviewDue := parseDueDate(input.ReviewDueAt, "review_due_at", "Tenggat penelaahan", s.now(), fields)
	examDue := parseDueDate(input.ExamDueAt, "exam_due_at", "Tenggat pemeriksaan", s.now(), fields)
	if len(fields) > 0 {
		appErr := httpx.ErrValidation("Tenggat kasus belum lengkap atau tidak valid.")
		appErr.Fields = fields
		return AssignResult{}, appErr
	}

	var (
		result       AssignResult
		previousID   *int64
		assignmentID int64
		assigneeName string
	)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			status            string
			previousReviewDue *time.Time
			previousExamDue   *time.Time
		)
		err := tx.QueryRow(ctx,
			`SELECT status, assigned_to, review_due_at, exam_due_at
			 FROM reports WHERE id = $1 FOR UPDATE`,
			reportID).Scan(&status, &previousID, &previousReviewDue, &previousExamDue)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound()
		}
		if err != nil {
			return fmt.Errorf("cases: baca kasus untuk penugasan: %w", err)
		}
		if status == string(workflow.Selesai) {
			return httpx.ErrConflict("Kasus sudah selesai dan tidak dapat ditugaskan.")
		}

		var name string
		err = tx.QueryRow(ctx,
			`SELECT name FROM users WHERE id = $1 AND role = $2 AND is_active`,
			input.UserID, auth.RoleSatgas).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			appErr := httpx.ErrValidation("Petugas yang dipilih tidak valid.")
			appErr.Fields = map[string]string{"user_id": "Petugas harus akun Satgas yang aktif."}
			return appErr
		}
		if err != nil {
			return fmt.Errorf("cases: periksa petugas: %w", err)
		}
		assigneeName = name

		var noteArg any
		if note != "" {
			noteArg = note
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO case_assignments (case_id, assigned_to, assigned_by, note)
			VALUES ($1, $2, $3, $4)
			RETURNING id, assigned_at`,
			reportID, input.UserID, actor.UserID, noteArg,
		).Scan(&assignmentID, &result.AssignedAt); err != nil {
			return fmt.Errorf("cases: simpan riwayat penugasan: %w", err)
		}

		if _, err := tx.Exec(ctx,
			`UPDATE reports
			 SET assigned_to = $2, review_due_at = $3, exam_due_at = $4, updated_at = now()
			 WHERE id = $1`,
			reportID, input.UserID, reviewDue, examDue); err != nil {
			return fmt.Errorf("cases: tetapkan penanggung jawab: %w", err)
		}

		detail := map[string]any{
			"to_user_id":    input.UserID,
			"to_user_name":  name,
			"assignment_id": assignmentID,
		}
		if previousID != nil {
			detail["from_user_id"] = *previousID
		}
		if err := s.audit.Log(ctx, tx, audit.Event{
			ActorType: audit.ActorUser,
			UserID:    &actor.UserID,
			Action:    audit.ActionCaseAssigned,
			Entity:    "report",
			EntityID:  &reportID,
			IP:        ip,
			Detail:    detail,
		}); err != nil {
			return err
		}

		deadlineDetail := map[string]any{
			"review_due_at": reviewDue.Format(dueDateLayout),
			"exam_due_at":   examDue.Format(dueDateLayout),
		}
		if previousReviewDue != nil {
			deadlineDetail["from_review_due_at"] = previousReviewDue.In(deadline.Jakarta).Format(dueDateLayout)
		}
		if previousExamDue != nil {
			deadlineDetail["from_exam_due_at"] = previousExamDue.In(deadline.Jakarta).Format(dueDateLayout)
		}
		return s.audit.Log(ctx, tx, audit.Event{
			ActorType: audit.ActorUser,
			UserID:    &actor.UserID,
			Action:    audit.ActionCaseDeadlineSet,
			Entity:    "report",
			EntityID:  &reportID,
			IP:        ip,
			Detail:    deadlineDetail,
		})
	})
	if err != nil {
		return AssignResult{}, err
	}
	result.AssignedTo = Assignee{ID: input.UserID, Name: assigneeName}
	result.ReviewDueAt = reviewDue
	result.ExamDueAt = examDue
	return result, nil
}

// parseDueDate memvalidasi tanggal tenggat YYYY-MM-DD dan mengubahnya menjadi
// akhir hari WIB. Tenggat wajib diisi dan tidak boleh di masa lalu karena
// tanggal dihitung per hari kalender.
func parseDueDate(raw, field, label string, now time.Time, fields map[string]string) time.Time {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		fields[field] = label + " wajib diisi."
		return time.Time{}
	}
	parsed, err := time.ParseInLocation(dueDateLayout, trimmed, deadline.Jakarta)
	if err != nil {
		fields[field] = label + " tidak valid (YYYY-MM-DD)."
		return time.Time{}
	}
	if parsed.Before(startOfDay(now)) {
		fields[field] = label + " tidak boleh di masa lalu."
		return time.Time{}
	}
	return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 23, 59, 59, 0, deadline.Jakarta)
}

// ListAssignments mengembalikan riwayat penugasan sebuah kasus (khusus admin).
func (s *Service) ListAssignments(ctx context.Context, actor Actor, reportID int64) (AssignmentList, error) {
	if actor.Role != auth.RoleAdmin {
		return AssignmentList{}, httpx.ErrForbidden()
	}

	var exists bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM reports WHERE id = $1)`, reportID).Scan(&exists); err != nil {
		return AssignmentList{}, fmt.Errorf("cases: periksa kasus: %w", err)
	}
	if !exists {
		return AssignmentList{}, httpx.ErrNotFound()
	}

	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.assigned_to, tu.name, a.assigned_by, bu.name,
		       COALESCE(a.note, ''), a.assigned_at
		FROM case_assignments a
		JOIN users tu ON tu.id = a.assigned_to
		JOIN users bu ON bu.id = a.assigned_by
		WHERE a.case_id = $1
		ORDER BY a.assigned_at DESC, a.id DESC`, reportID)
	if err != nil {
		return AssignmentList{}, fmt.Errorf("cases: baca riwayat penugasan: %w", err)
	}
	defer rows.Close()

	items := make([]AssignmentView, 0, 4)
	for rows.Next() {
		var item AssignmentView
		if err := rows.Scan(
			&item.ID,
			&item.AssignedTo.ID,
			&item.AssignedTo.Name,
			&item.AssignedBy.ID,
			&item.AssignedBy.Name,
			&item.Note,
			&item.AssignedAt,
		); err != nil {
			return AssignmentList{}, fmt.Errorf("cases: baca riwayat penugasan: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return AssignmentList{}, fmt.Errorf("cases: iterasi riwayat penugasan: %w", err)
	}
	return AssignmentList{Items: items}, nil
}
