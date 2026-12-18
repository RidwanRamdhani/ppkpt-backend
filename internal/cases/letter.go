package cases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/letter"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
	"github.com/jackc/pgx/v5"
)

// LetterMemberView adalah satu baris tabel surat tugas yang tersimpan.
type LetterMemberView struct {
	UserID      int64  `json:"user_id"`
	Name        string `json:"name"`
	NIP         string `json:"nip"`
	Description string `json:"description"`
}

// LetterSummary adalah metadata surat tugas (tanpa isi PDF).
type LetterSummary struct {
	ID           int64              `json:"id"`
	LetterNumber string             `json:"letter_number"`
	LetterDate   string             `json:"letter_date"`
	ChairName    string             `json:"chair_name"`
	ChairNIP     string             `json:"chair_nip"`
	Members      []LetterMemberView `json:"members"`
	IssuedAt     time.Time          `json:"issued_at"`
	// Status MENUNGGU_TTD (draf, belum dikirim) atau TERKIRIM (versi
	// bertanda tangan sudah diunggah dan dikirim ke petugas).
	Status   string     `json:"status"`
	SignedAt *time.Time `json:"signed_at,omitempty"`
}

const (
	LetterStatusAwaitingSignature = "MENUNGGU_TTD"
	LetterStatusSent              = "TERKIRIM"
)

// LetterDefaults adalah nilai awal form surat tugas: Ketua Satgas pada surat
// terakhir agar admin tidak perlu mengetik ulang.
type LetterDefaults struct {
	ChairName string `json:"chair_name"`
	ChairNIP  string `json:"chair_nip"`
}

// letterQuerier dipenuhi *pgxpool.Pool dan pgx.Tx sehingga pratinjau (tanpa
// transaksi) dan penyimpanan (dalam transaksi penugasan) memakai kode sama.
type letterQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// letterMember adalah petugas yang sudah diverifikasi sebagai Satgas aktif.
type letterMember struct {
	LetterMemberView
	inputNIP string
}

// PreviewLetter merender PDF surat tugas dari isi form penugasan tanpa
// menyimpan apa pun. Dipakai admin untuk memeriksa dokumen sebelum menyimpan.
func (s *Service) PreviewLetter(ctx context.Context, actor Actor, reportID int64, input AssignInput) ([]byte, string, error) {
	if actor.Role != auth.RoleAdmin {
		return nil, "", httpx.ErrForbidden()
	}
	valid, err := validateLetterRequest(input)
	if err != nil {
		return nil, "", err
	}

	var caseNumber, status string
	err = s.pool.QueryRow(ctx,
		`SELECT case_number, status FROM reports WHERE id = $1`, reportID).Scan(&caseNumber, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", httpx.ErrNotFound()
	}
	if err != nil {
		return nil, "", fmt.Errorf("cases: baca kasus untuk surat tugas: %w", err)
	}
	if status == string(workflow.Selesai) {
		return nil, "", httpx.ErrConflict("Kasus sudah selesai dan tidak dapat ditugaskan.")
	}

	// Nomor surat yang sudah dipakai diberitahukan sejak pratinjau agar admin
	// tidak perlu kembali dari tahap simpan.
	if err := checkLetterNumber(ctx, s.pool, valid.number); err != nil {
		return nil, "", err
	}
	members, err := resolveLetterMembers(ctx, s.pool, valid.members)
	if err != nil {
		return nil, "", err
	}
	pdf, err := letter.Render(letterData(valid, caseNumber, members))
	if err != nil {
		return nil, "", fmt.Errorf("cases: render surat tugas: %w", err)
	}
	return pdf, letter.FileName(caseNumber), nil
}

// validateLetterRequest memvalidasi PJ dan isi surat untuk pratinjau.
func validateLetterRequest(input AssignInput) (validLetter, error) {
	fields := make(map[string]string)
	if input.UserID <= 0 {
		fields["user_id"] = "Pilih petugas Satgas yang aktif."
	}
	if input.Letter == nil {
		appErr := httpx.ErrValidation("Data surat tugas wajib diisi.")
		appErr.Fields = map[string]string{"letter": "Data surat tugas wajib diisi."}
		return validLetter{}, appErr
	}
	valid := validateLetter(*input.Letter, input.UserID, fields)
	if len(fields) > 0 {
		appErr := httpx.ErrValidation(letterValidationTitle)
		appErr.Fields = fields
		return validLetter{}, appErr
	}
	return valid, nil
}

// resolveLetterMembers memastikan seluruh petugas adalah akun Satgas aktif
// dan melengkapi nama, email, serta NIP. NIP dari form diutamakan; bila kosong
// dipakai NIP yang tersimpan pada akun.
func resolveLetterMembers(ctx context.Context, q letterQuerier, members []LetterMemberInput) ([]letterMember, error) {
	ids := make([]int64, len(members))
	for i, member := range members {
		ids[i] = member.UserID
	}

	rows, err := q.Query(ctx, `
		SELECT id, name, COALESCE(nip, '')
		FROM users
		WHERE id = ANY($1) AND role = $2 AND is_active`, ids, auth.RoleSatgas)
	if err != nil {
		return nil, fmt.Errorf("cases: baca petugas surat tugas: %w", err)
	}
	defer rows.Close()

	type account struct{ name, nip string }
	found := make(map[int64]account, len(ids))
	for rows.Next() {
		var (
			id  int64
			acc account
		)
		if err := rows.Scan(&id, &acc.name, &acc.nip); err != nil {
			return nil, fmt.Errorf("cases: baca petugas surat tugas: %w", err)
		}
		found[id] = acc
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cases: iterasi petugas surat tugas: %w", err)
	}

	out := make([]letterMember, 0, len(members))
	for i, member := range members {
		acc, ok := found[member.UserID]
		if !ok {
			field := letterMembersField
			if i == 0 {
				field = "user_id"
			}
			appErr := httpx.ErrValidation("Petugas yang dipilih tidak valid.")
			appErr.Fields = map[string]string{field: "Petugas harus akun Satgas yang aktif."}
			return nil, appErr
		}
		nip := member.NIP
		if nip == "" {
			nip = acc.nip
		}
		description := letter.MemberDescription
		if i == 0 {
			description = letter.LeadDescription
		}
		out = append(out, letterMember{
			LetterMemberView: LetterMemberView{
				UserID:      member.UserID,
				Name:        acc.name,
				NIP:         nip,
				Description: description,
			},
			inputNIP: member.NIP,
		})
	}
	return out, nil
}

func letterData(valid validLetter, caseNumber string, members []letterMember) letter.Data {
	rows := make([]letter.Member, len(members))
	for i, m := range members {
		rows[i] = letter.Member{Name: m.Name, NIP: m.NIP, Description: m.Description}
	}
	return letter.Data{
		LetterNumber: valid.number,
		LetterDate:   valid.date,
		City:         letter.DefaultCity,
		ChairName:    valid.chairName,
		ChairNIP:     valid.chairNIP,
		CaseNumber:   strings.TrimSpace(caseNumber),
		Members:      rows,
	}
}

// checkLetterNumber menolak nomor surat yang sudah dipakai surat tugas lain.
// Constraint UNIQUE di database tetap menjadi pengaman terakhir.
func checkLetterNumber(ctx context.Context, q letterQuerier, number string) error {
	var taken bool
	if err := q.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM assignment_letters WHERE letter_number = $1)`,
		number).Scan(&taken); err != nil {
		return fmt.Errorf("cases: periksa nomor surat: %w", err)
	}
	if taken {
		appErr := httpx.ErrValidation("Nomor surat sudah dipakai surat tugas lain.")
		appErr.Fields = map[string]string{letterFieldPrefix + "letter_number": "Nomor surat sudah dipakai surat tugas lain."}
		return appErr
	}
	return nil
}

// issueLetter merender dan menyimpan surat tugas sebagai DRAF beserta
// penugasan yang tertunda (calon PJ dan tenggat), memperbarui NIP akun yang
// diisi admin, dan mencatat audit. Surat belum dikirim dan PJ belum
// ditetapkan: keduanya terjadi setelah versi bertanda tangan diunggah
// (UploadSignedLetter).
func (s *Service) issueLetter(
	ctx context.Context,
	tx pgx.Tx,
	actor Actor,
	reportID int64,
	caseNumber string,
	valid validLetter,
	pending assignment,
	ip string,
) (LetterSummary, error) {
	if err := checkLetterNumber(ctx, tx, valid.number); err != nil {
		return LetterSummary{}, err
	}
	// Satu kasus hanya boleh punya satu surat yang menunggu tanda tangan,
	// agar tidak ada dua calon PJ yang bersaing.
	var waiting bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM assignment_letters
		               WHERE case_id = $1 AND signed_at IS NULL AND assignee_id IS NOT NULL)`,
		reportID).Scan(&waiting); err != nil {
		return LetterSummary{}, fmt.Errorf("cases: periksa surat menunggu: %w", err)
	}
	if waiting {
		return LetterSummary{}, httpx.ErrConflict("Kasus ini sudah memiliki surat tugas yang menunggu tanda tangan. Upload surat tersebut terlebih dahulu.")
	}

	members, err := resolveLetterMembers(ctx, tx, valid.members)
	if err != nil {
		return LetterSummary{}, err
	}
	pdf, err := letter.Render(letterData(valid, caseNumber, members))
	if err != nil {
		return LetterSummary{}, fmt.Errorf("cases: render surat tugas: %w", err)
	}

	views := make([]LetterMemberView, len(members))
	memberIDs := make([]int64, len(members))
	for i, m := range members {
		views[i] = m.LetterMemberView
		memberIDs[i] = m.UserID
	}
	membersJSON, err := json.Marshal(views)
	if err != nil {
		return LetterSummary{}, fmt.Errorf("cases: susun anggota surat tugas: %w", err)
	}

	summary := LetterSummary{
		LetterNumber: valid.number,
		LetterDate:   valid.date.Format(dueDateLayout),
		ChairName:    valid.chairName,
		ChairNIP:     valid.chairNIP,
		Members:      views,
		Status:       LetterStatusAwaitingSignature,
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO assignment_letters
			(case_id, letter_number, letter_date, city, chair_name, chair_nip,
			 members, pdf, created_by, assignee_id, assign_note, review_due_at, exam_due_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULLIF($11, ''), $12, $13)
		RETURNING id, created_at`,
		reportID, valid.number, valid.date, letter.DefaultCity, valid.chairName, valid.chairNIP,
		membersJSON, pdf, actor.UserID, pending.userID, pending.note, pending.reviewDue, pending.examDue,
	).Scan(&summary.ID, &summary.IssuedAt); err != nil {
		return LetterSummary{}, fmt.Errorf("cases: simpan surat tugas: %w", err)
	}

	// NIP yang diisi admin disimpan ke akun agar surat berikutnya terisi
	// otomatis. NIP kosong tidak menghapus NIP yang sudah ada.
	for _, m := range members {
		if m.inputNIP == "" {
			continue
		}
		if _, err := tx.Exec(ctx,
			`UPDATE users SET nip = $2 WHERE id = $1 AND nip IS DISTINCT FROM $2`,
			m.UserID, m.inputNIP); err != nil {
			return LetterSummary{}, fmt.Errorf("cases: simpan NIP petugas: %w", err)
		}
	}

	if err := s.audit.Log(ctx, tx, audit.Event{
		ActorType: audit.ActorUser,
		UserID:    &actor.UserID,
		Action:    audit.ActionAssignmentLetterIssued,
		Entity:    "report",
		EntityID:  &reportID,
		IP:        ip,
		Detail: map[string]any{
			"letter_id":     summary.ID,
			"letter_number": valid.number,
			"assignee_id":   pending.userID,
			"member_ids":    memberIDs,
		},
	}); err != nil {
		return LetterSummary{}, err
	}
	return summary, nil
}

// LetterDefaults mengembalikan Ketua Satgas pada surat tugas terakhir.
func (s *Service) LetterDefaults(ctx context.Context, actor Actor) (LetterDefaults, error) {
	if actor.Role != auth.RoleAdmin {
		return LetterDefaults{}, httpx.ErrForbidden()
	}
	var defaults LetterDefaults
	err := s.pool.QueryRow(ctx, `
		SELECT chair_name, chair_nip FROM assignment_letters
		ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&defaults.ChairName, &defaults.ChairNIP)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return LetterDefaults{}, fmt.Errorf("cases: baca default surat tugas: %w", err)
	}
	return defaults, nil
}
