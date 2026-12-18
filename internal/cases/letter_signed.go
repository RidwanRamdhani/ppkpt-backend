package cases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/evidence"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/letter"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/db"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
	"github.com/jackc/pgx/v5"
)

// MaxSignedLetterBytes adalah batas ukuran PDF surat tugas bertanda tangan
// (sama dengan batas berkas bukti).
const MaxSignedLetterBytes = 10 << 20

const maxPendingLetters = 100

// PendingLetter adalah surat tugas yang masih menunggu tanda tangan Ketua
// Satgas, untuk daftar di halaman admin.
type PendingLetter struct {
	CaseID     int64  `json:"case_id"`
	CaseNumber string `json:"case_number"`
	LetterSummary
}

// PendingLetterList adalah respons GET /api/admin/assignment-letters/pending.
type PendingLetterList struct {
	Items []PendingLetter `json:"items"`
}

// UploadSignedLetter menyimpan PDF surat tugas yang sudah ditandatangani
// untuk surat terbaru sebuah kasus, menetapkan PJ dan tenggat yang tertunda
// pada surat itu, lalu mengirimkan surat ke setiap petugas di tabel surat.
// Mengunggah ulang hanya mengganti berkas dan mengirim ulang email (mis. bila
// berkas pertama salah); penugasan tidak diterapkan dua kali.
func (s *Service) UploadSignedLetter(
	ctx context.Context,
	actor Actor,
	reportID int64,
	pdf []byte,
	filename string,
	ip string,
) (LetterSummary, error) {
	if actor.Role != auth.RoleAdmin {
		return LetterSummary{}, httpx.ErrForbidden()
	}
	if err := validateSignedPDF(pdf); err != nil {
		return LetterSummary{}, err
	}
	filename = evidence.SanitizeFilename(filename)

	var (
		summary    LetterSummary
		caseNumber string
	)
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var (
			letterDate  time.Time
			membersJSON []byte
			previously  *time.Time
			status      string
			assigneeID  *int64
			assignNote  *string
			reviewDue   *time.Time
			examDue     *time.Time
		)
		// Baris reports ikut dikunci karena penugasan diterapkan di sini.
		err := tx.QueryRow(ctx, `
			SELECT l.id, l.letter_number, l.letter_date, l.chair_name, l.chair_nip,
			       l.members, l.created_at, l.signed_at, r.case_number, r.status,
			       l.assignee_id, l.assign_note, l.review_due_at, l.exam_due_at
			FROM assignment_letters l
			JOIN reports r ON r.id = l.case_id
			WHERE l.case_id = $1
			ORDER BY l.created_at DESC, l.id DESC
			LIMIT 1
			FOR UPDATE OF l, r`, reportID).Scan(
			&summary.ID, &summary.LetterNumber, &letterDate, &summary.ChairName, &summary.ChairNIP,
			&membersJSON, &summary.IssuedAt, &previously, &caseNumber, &status,
			&assigneeID, &assignNote, &reviewDue, &examDue)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound()
		}
		if err != nil {
			return fmt.Errorf("cases: baca surat tugas untuk tanda tangan: %w", err)
		}
		summary.LetterDate = letterDate.Format(dueDateLayout)
		if err := json.Unmarshal(membersJSON, &summary.Members); err != nil {
			return fmt.Errorf("cases: baca anggota surat tugas: %w", err)
		}

		// Upload pertama menerapkan penugasan yang tertunda: calon PJ baru
		// menjadi PJ setelah surat ditandatangani.
		applied := false
		if previously == nil && assigneeID != nil {
			if status == string(workflow.Selesai) {
				return httpx.ErrConflict("Kasus sudah selesai dan tidak dapat ditugaskan.")
			}
			name, err := activeSatgasName(ctx, tx, *assigneeID)
			if err != nil {
				return httpx.ErrConflict("Calon penanggung jawab pada surat ini sudah tidak aktif. Buat penugasan baru.")
			}
			pending := assignment{userID: *assigneeID, userName: name, reviewDue: *reviewDue, examDue: *examDue}
			if assignNote != nil {
				pending.note = *assignNote
			}
			_, assignmentID, err := s.applyAssignment(ctx, tx, actor, reportID, pending, ip)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx,
				`UPDATE assignment_letters SET assignment_id = $2 WHERE id = $1`,
				summary.ID, assignmentID); err != nil {
				return fmt.Errorf("cases: tautkan surat ke penugasan: %w", err)
			}
			applied = true
		}

		var signedAt time.Time
		if err := tx.QueryRow(ctx, `
			UPDATE assignment_letters
			SET signed_pdf = $2, signed_filename = $3, signed_at = now(), signed_uploaded_by = $4
			WHERE id = $1
			RETURNING signed_at`,
			summary.ID, pdf, filename, actor.UserID).Scan(&signedAt); err != nil {
			return fmt.Errorf("cases: simpan surat tugas bertanda tangan: %w", err)
		}
		summary.SignedAt = &signedAt
		summary.Status = LetterStatusSent

		return s.audit.Log(ctx, tx, audit.Event{
			ActorType: audit.ActorUser,
			UserID:    &actor.UserID,
			Action:    audit.ActionAssignmentLetterSigned,
			Entity:    "report",
			EntityID:  &reportID,
			IP:        ip,
			Detail: map[string]any{
				"letter_id":     summary.ID,
				"letter_number": summary.LetterNumber,
				"replaced":      previously != nil,
				"assigned":      applied,
				"size_bytes":    len(pdf),
			},
		})
	})
	if err != nil {
		return LetterSummary{}, err
	}

	s.sendSignedLetter(ctx, strings.TrimSpace(caseNumber), summary, pdf)
	return summary, nil
}

// validateSignedPDF memastikan berkas adalah PDF dan tidak melebihi batas.
func validateSignedPDF(pdf []byte) error {
	field := func(message string) error {
		appErr := httpx.ErrValidation(message)
		appErr.Fields = map[string]string{"file": message}
		return appErr
	}
	switch {
	case len(pdf) == 0:
		return field("Pilih berkas PDF surat tugas yang sudah ditandatangani.")
	case len(pdf) > MaxSignedLetterBytes:
		return field("Ukuran berkas maksimal 10 MB.")
	case !bytes.HasPrefix(pdf, []byte("%PDF-")):
		return field("Berkas harus berformat PDF.")
	}
	return nil
}

// sendSignedLetter mengirim surat bertanda tangan ke petugas yang masih aktif.
// Best-effort: kegagalan email tidak membatalkan unggahan karena surat tetap
// tersedia di halaman detail kasus.
func (s *Service) sendSignedLetter(ctx context.Context, caseNumber string, summary LetterSummary, pdf []byte) {
	if s.notifier == nil || len(summary.Members) == 0 {
		return
	}
	ids := make([]int64, len(summary.Members))
	for i, m := range summary.Members {
		ids[i] = m.UserID
	}
	rows, err := s.pool.Query(ctx,
		`SELECT name, email FROM users WHERE id = ANY($1) AND is_active`, ids)
	if err != nil {
		s.logger.Warn("gagal membaca penerima surat tugas", "letter_id", summary.ID, "err", err)
		return
	}
	defer rows.Close()

	filename := letter.FileName(caseNumber)
	for rows.Next() {
		var name, email string
		if err := rows.Scan(&name, &email); err != nil {
			s.logger.Warn("gagal membaca penerima surat tugas", "letter_id", summary.ID, "err", err)
			return
		}
		s.notifier.SendAssignmentLetter(email, name, caseNumber, summary.LetterNumber, filename, pdf)
	}
	if err := rows.Err(); err != nil {
		s.logger.Warn("gagal membaca penerima surat tugas", "letter_id", summary.ID, "err", err)
	}
}

// PendingLetters mengembalikan surat tugas terbaru per kasus yang belum
// ditandatangani (khusus admin).
func (s *Service) PendingLetters(ctx context.Context, actor Actor) (PendingLetterList, error) {
	if actor.Role != auth.RoleAdmin {
		return PendingLetterList{}, httpx.ErrForbidden()
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, letter_number, letter_date, chair_name, chair_nip, members, created_at,
		       case_id, case_number
		FROM (
			SELECT DISTINCT ON (l.case_id)
			       l.id, l.letter_number, l.letter_date, l.chair_name, l.chair_nip, l.members,
			       l.created_at, l.signed_at, l.case_id, r.case_number
			FROM assignment_letters l
			JOIN reports r ON r.id = l.case_id
			ORDER BY l.case_id, l.created_at DESC, l.id DESC
		) latest
		WHERE signed_at IS NULL
		ORDER BY created_at DESC
		LIMIT $1`, maxPendingLetters)
	if err != nil {
		return PendingLetterList{}, fmt.Errorf("cases: daftar surat menunggu tanda tangan: %w", err)
	}
	defer rows.Close()

	items := make([]PendingLetter, 0, 8)
	for rows.Next() {
		var (
			item        PendingLetter
			letterDate  time.Time
			membersJSON []byte
		)
		if err := rows.Scan(&item.ID, &item.LetterNumber, &letterDate, &item.ChairName, &item.ChairNIP,
			&membersJSON, &item.IssuedAt, &item.CaseID, &item.CaseNumber); err != nil {
			return PendingLetterList{}, fmt.Errorf("cases: baca surat menunggu tanda tangan: %w", err)
		}
		item.CaseNumber = strings.TrimSpace(item.CaseNumber)
		item.LetterDate = letterDate.Format(dueDateLayout)
		item.Status = LetterStatusAwaitingSignature
		if err := json.Unmarshal(membersJSON, &item.Members); err != nil {
			return PendingLetterList{}, fmt.Errorf("cases: baca anggota surat tugas: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return PendingLetterList{}, fmt.Errorf("cases: iterasi surat menunggu tanda tangan: %w", err)
	}
	return PendingLetterList{Items: items}, nil
}

// LatestLetter mengembalikan metadata surat tugas terbaru sebuah kasus.
// Satgas hanya melihat surat yang sudah ditandatangani; admin melihat juga
// draf yang menunggu tanda tangan.
func (s *Service) LatestLetter(ctx context.Context, actor Actor, reportID int64) (LetterSummary, error) {
	if actor.Role != auth.RoleAdmin && actor.Role != auth.RoleSatgas {
		return LetterSummary{}, httpx.ErrForbidden()
	}
	summary, _, _, err := s.loadLetter(ctx, reportID, actor.Role == auth.RoleSatgas, pdfNone)
	return summary, err
}

// LetterPDF mengembalikan PDF surat tugas terbaru dan mencatat unduhan.
//
// Satgas selalu menerima versi bertanda tangan (404 bila belum ada). Admin
// menerima versi bertanda tangan bila sudah ada, atau draf hasil generate;
// draft=true memaksa draf (untuk dicetak dan ditandatangani).
func (s *Service) LetterPDF(ctx context.Context, actor Actor, reportID int64, draft bool, ip string) ([]byte, string, error) {
	if actor.Role != auth.RoleAdmin && actor.Role != auth.RoleSatgas {
		return nil, "", httpx.ErrForbidden()
	}
	signedOnly := actor.Role == auth.RoleSatgas
	source := pdfSignedOrDraft
	switch {
	case signedOnly:
		source = pdfSigned
	case draft:
		source = pdfDraft
	}
	summary, caseNumber, pdf, err := s.loadLetter(ctx, reportID, signedOnly, source)
	if err != nil {
		return nil, "", err
	}

	version := "TTD"
	if summary.Status != LetterStatusSent || source == pdfDraft {
		version = "DRAF"
	}
	userID := actor.UserID
	if err := s.audit.Log(ctx, s.pool, audit.Event{
		ActorType: audit.ActorUser,
		UserID:    &userID,
		Action:    audit.ActionAssignmentLetterDownloaded,
		Entity:    "report",
		EntityID:  &reportID,
		IP:        ip,
		Detail:    map[string]any{"letter_id": summary.ID, "version": version},
	}); err != nil {
		s.logger.Warn("gagal mencatat audit unduh surat tugas", "report_id", reportID, "err", err)
	}

	filename := letter.FileName(caseNumber)
	if version == "DRAF" {
		filename = "Draf-" + filename
	}
	return pdf, filename, nil
}

// Ekspresi kolom PDF yang dibaca loadLetter. Nilainya konstanta, bukan input
// pengguna.
const (
	pdfNone          = "NULL::bytea"
	pdfDraft         = "l.pdf"
	pdfSigned        = "l.signed_pdf"
	pdfSignedOrDraft = "COALESCE(l.signed_pdf, l.pdf)"
)

// loadLetter membaca surat tugas terbaru sebuah kasus. signedOnly membatasi
// pada surat yang sudah ditandatangani. pdfExpr memilih PDF yang dibaca agar
// kolom BYTEA tidak dibaca bila hanya metadata yang dibutuhkan.
func (s *Service) loadLetter(ctx context.Context, reportID int64, signedOnly bool, pdfExpr string) (LetterSummary, string, []byte, error) {
	condition := ""
	if signedOnly {
		condition = " AND l.signed_at IS NOT NULL"
	}
	var (
		summary     LetterSummary
		caseNumber  string
		letterDate  time.Time
		membersJSON []byte
		pdf         []byte
	)
	err := s.pool.QueryRow(ctx, `
		SELECT l.id, l.letter_number, l.letter_date, l.chair_name, l.chair_nip,
		       l.members, l.created_at, l.signed_at, r.case_number, `+pdfExpr+`
		FROM assignment_letters l
		JOIN reports r ON r.id = l.case_id
		WHERE l.case_id = $1`+condition+`
		ORDER BY l.created_at DESC, l.id DESC
		LIMIT 1`, reportID).Scan(
		&summary.ID, &summary.LetterNumber, &letterDate, &summary.ChairName, &summary.ChairNIP,
		&membersJSON, &summary.IssuedAt, &summary.SignedAt, &caseNumber, &pdf)
	if errors.Is(err, pgx.ErrNoRows) {
		return LetterSummary{}, "", nil, httpx.ErrNotFound()
	}
	if err != nil {
		return LetterSummary{}, "", nil, fmt.Errorf("cases: baca surat tugas: %w", err)
	}
	summary.LetterDate = letterDate.Format(dueDateLayout)
	summary.Status = LetterStatusAwaitingSignature
	if summary.SignedAt != nil {
		summary.Status = LetterStatusSent
	}
	if err := json.Unmarshal(membersJSON, &summary.Members); err != nil {
		return LetterSummary{}, "", nil, fmt.Errorf("cases: baca anggota surat tugas: %w", err)
	}
	return summary, strings.TrimSpace(caseNumber), pdf, nil
}
