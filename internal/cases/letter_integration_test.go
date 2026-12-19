package cases_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/cases"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/letter"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/notification"
)

// letterMailbox menangkap email surat tugas beserta lampirannya.
type letterMailbox struct {
	mu   sync.Mutex
	sent map[string][]byte // penerima -> lampiran
}

func (m *letterMailbox) Send(to, _, _ string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent[to] = nil
}

func (m *letterMailbox) SendWithAttachment(to, _, _, _, _ string, data []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent[to] = data
}

func TestIntegrasiSuratTugas(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	mailbox := &letterMailbox{sent: map[string][]byte{}}
	svc := cases.NewService(e.pool, nil, audit.NewService(), notification.New(mailbox, nil), nil, cases.Options{})

	reportID := e.report(reportSeed{suffix: "61", status: "DILAPORKAN", violation: "FISIK"})
	admin := cases.Actor{UserID: e.satgasA, Role: auth.RoleAdmin}
	satgas := cases.Actor{UserID: e.satgasB, Role: auth.RoleSatgas}
	manualNumber := "777/ST/MANUAL/2026"
	year := time.Now().In(deadline.Jakarta).Year()
	autoNumber := regexp.MustCompile(fmt.Sprintf(`^\d{3,}/ST/PPKPT/[IVX]+/%d$`, year))
	letterSeq := func() int {
		t.Helper()
		var value int
		if err := e.pool.QueryRow(ctx,
			`SELECT COALESCE((SELECT last_value FROM letter_sequences WHERE kind = 'ST' AND period = $1), 0)`,
			year).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}

	input := cases.AssignInput{
		UserID: e.satgasB, ReviewDueAt: dueDate(7), ExamDueAt: dueDate(30),
		Letter: &cases.LetterInput{
			// Nomor manual dari klien lama diabaikan; sistem yang menerbitkan.
			LetterNumber: manualNumber,
			LetterDate:   "2026-12-17",
			ChairName:    "Ketua Satgas Uji",
			ChairNIP:     "1001",
			Members: []cases.LetterMemberInput{
				{UserID: e.satgasA, NIP: "1987" + e.prefix},
			},
		},
	}

	// Pratinjau tidak menyimpan apa pun dan tidak mengalokasikan nomor.
	seqBefore := letterSeq()
	preview, filename, err := svc.PreviewLetter(ctx, admin, reportID, input)
	if err != nil {
		t.Fatalf("PreviewLetter: %v", err)
	}
	if !bytes.HasPrefix(preview, []byte("%PDF")) || filename == "" {
		t.Fatalf("pratinjau bukan PDF (%q)", filename)
	}
	if seqAfter := letterSeq(); seqAfter != seqBefore {
		t.Fatalf("pratinjau mengalokasikan nomor: %d -> %d", seqBefore, seqAfter)
	}
	var stored int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM assignment_letters WHERE case_id = $1`, reportID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("pratinjau menyimpan %d surat", stored)
	}

	// Simpan penugasan: surat tersimpan sebagai draf dan BELUM dikirim.
	result, err := svc.Assign(ctx, admin, reportID, input, "203.0.113.7")
	if err != nil {
		t.Fatalf("Assign dengan surat: %v", err)
	}
	if result.Letter == nil || result.Letter.ID == 0 ||
		result.Letter.Status != cases.LetterStatusAwaitingSignature ||
		!autoNumber.MatchString(result.Letter.LetterNumber) || result.Letter.LetterNumber == manualNumber {
		t.Fatalf("surat draf tidak terbit: %+v", result.Letter)
	}
	number := result.Letter.LetterNumber
	if after := letterSeq(); after != seqBefore+1 {
		t.Errorf("nomor urut surat tugas = %d, ingin %d", after, seqBefore+1)
	}
	members := result.Letter.Members
	if len(members) != 2 || members[0].UserID != e.satgasB || members[0].Description != letter.LeadDescription ||
		members[1].UserID != e.satgasA || members[1].NIP != "1987"+e.prefix {
		t.Fatalf("anggota surat = %+v", members)
	}
	if len(mailbox.sent) != 0 {
		t.Fatalf("surat draf sudah terkirim ke %d penerima", len(mailbox.sent))
	}

	// PJ belum ditetapkan sebelum surat ditandatangani.
	if !result.Pending {
		t.Errorf("penugasan bersurat seharusnya pending")
	}
	assertAssignee := func(want *int64, wantHistory int) {
		t.Helper()
		var (
			assignedTo *int64
			reviewDue  *time.Time
			history    int
		)
		if err := e.pool.QueryRow(ctx, `
			SELECT assigned_to, review_due_at,
			       (SELECT count(*) FROM case_assignments WHERE case_id = $1)
			FROM reports WHERE id = $1`, reportID).Scan(&assignedTo, &reviewDue, &history); err != nil {
			t.Fatal(err)
		}
		switch {
		case want == nil && assignedTo != nil:
			t.Errorf("PJ sudah ditetapkan (%d) sebelum surat ditandatangani", *assignedTo)
		case want != nil && (assignedTo == nil || *assignedTo != *want || reviewDue == nil):
			t.Errorf("PJ = %v, ingin %d dengan tenggat", assignedTo, *want)
		}
		if history != wantHistory {
			t.Errorf("riwayat penugasan = %d, ingin %d", history, wantHistory)
		}
	}
	assertAssignee(nil, 0)

	unassigned, err := svc.List(ctx, admin, cases.Filter{Assigned: "none", Page: 1, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range unassigned.Items.([]cases.SatgasListItem) {
		if item.ID == reportID {
			t.Errorf("kasus yang suratnya menunggu tanda tangan masih tampil sebagai belum ditugaskan")
		}
	}

	// Kasus yang suratnya menunggu tidak bisa ditugaskan lagi.
	again := input
	againLetter := *input.Letter
	againLetter.LetterNumber = number + "-ULANG"
	again.Letter = &againLetter
	if _, err := svc.Assign(ctx, admin, reportID, again, ""); appErrorOf(t, err).Status != http.StatusConflict {
		t.Errorf("penugasan ganda saat menunggu tanda tangan: %v", err)
	}

	var nip string
	if err := e.pool.QueryRow(ctx, `SELECT COALESCE(nip, '') FROM users WHERE id = $1`, e.satgasA).Scan(&nip); err != nil {
		t.Fatal(err)
	}
	if nip != "1987"+e.prefix {
		t.Errorf("NIP akun = %q, ingin tersimpan dari form", nip)
	}

	// Satgas belum boleh melihat draf; admin bisa mengunduh draf.
	if _, err := svc.LatestLetter(ctx, satgas, reportID); appErrorOf(t, err).Status != http.StatusNotFound {
		t.Errorf("Satgas melihat draf: %v", err)
	}
	if _, _, err := svc.LetterPDF(ctx, satgas, reportID, false, ""); appErrorOf(t, err).Status != http.StatusNotFound {
		t.Errorf("Satgas mengunduh draf: %v", err)
	}
	draft, draftName, err := svc.LetterPDF(ctx, admin, reportID, true, "")
	if err != nil || !bytes.HasPrefix(draft, []byte("%PDF")) || draftName[:5] != "Draf-" {
		t.Fatalf("admin unduh draf: %q %v", draftName, err)
	}

	pending, err := svc.PendingLetters(ctx, admin)
	if err != nil {
		t.Fatalf("PendingLetters: %v", err)
	}
	found := false
	for _, item := range pending.Items {
		if item.CaseID == reportID && item.ID == result.Letter.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("surat draf tidak ada di daftar menunggu tanda tangan: %+v", pending.Items)
	}

	// Berkas bukan PDF ditolak.
	if _, err := svc.UploadSignedLetter(ctx, admin, reportID, []byte("bukan pdf"), "ttd.pdf", ""); appErrorOf(t, err).Fields["file"] == "" {
		t.Fatalf("berkas bukan PDF seharusnya ditolak: %v", err)
	}
	// Satgas tidak boleh mengunggah.
	if _, err := svc.UploadSignedLetter(ctx, satgas, reportID, []byte("%PDF-1.4 ttd"), "ttd.pdf", ""); appErrorOf(t, err).Status != http.StatusForbidden {
		t.Fatalf("Satgas mengunggah surat: %v", err)
	}

	signedPDF := []byte("%PDF-1.4 surat bertanda tangan " + e.prefix)
	signed, err := svc.UploadSignedLetter(ctx, admin, reportID, signedPDF, `C:\scan\surat ttd.pdf`, "203.0.113.9")
	if err != nil {
		t.Fatalf("UploadSignedLetter: %v", err)
	}
	if signed.Status != cases.LetterStatusSent || signed.SignedAt == nil || signed.ID != result.Letter.ID {
		t.Fatalf("status setelah unggah = %+v", signed)
	}
	assertAssignee(&e.satgasB, 1)

	// Unggah ulang mengganti berkas tanpa menugaskan dua kali.
	if _, err := svc.UploadSignedLetter(ctx, admin, reportID, signedPDF, "ttd-revisi.pdf", ""); err != nil {
		t.Fatalf("unggah ulang: %v", err)
	}
	assertAssignee(&e.satgasB, 1)

	// Surat bertanda tangan terkirim ke kedua petugas.
	for _, id := range []int64{e.satgasA, e.satgasB} {
		var email string
		if err := e.pool.QueryRow(ctx, `SELECT email FROM users WHERE id = $1`, id).Scan(&email); err != nil {
			t.Fatal(err)
		}
		if got := mailbox.sent[email]; !bytes.Equal(got, signedPDF) {
			t.Errorf("lampiran untuk %s = %q, ingin PDF bertanda tangan", email, got)
		}
	}

	latest, err := svc.LatestLetter(ctx, satgas, reportID)
	if err != nil || latest.Status != cases.LetterStatusSent || latest.LetterDate != "2026-12-17" || len(latest.Members) != 2 {
		t.Fatalf("LatestLetter Satgas = %+v, %v", latest, err)
	}
	pdf, _, err := svc.LetterPDF(ctx, satgas, reportID, false, "203.0.113.8")
	if err != nil || !bytes.Equal(pdf, signedPDF) {
		t.Fatalf("Satgas seharusnya menerima PDF bertanda tangan: %v", err)
	}

	pending, err = svc.PendingLetters(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range pending.Items {
		if item.CaseID == reportID {
			t.Errorf("surat yang sudah ditandatangani masih menunggu: %+v", item)
		}
	}

	for action, want := range map[string]int{
		"ASSIGNMENT_LETTER_ISSUED":     1,
		"ASSIGNMENT_LETTER_SIGNED":     2,
		"CASE_ASSIGNED":                1,
		"ASSIGNMENT_LETTER_DOWNLOADED": 2,
	} {
		var got int
		if err := e.pool.QueryRow(ctx, `
			SELECT count(*) FROM audit_logs WHERE action = $1 AND entity = 'report' AND entity_id = $2`,
			action, reportID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("audit %s = %d, ingin %d", action, got, want)
		}
	}

	defaults, err := svc.LetterDefaults(ctx, admin)
	if err != nil || defaults.ChairName != "Ketua Satgas Uji" || defaults.ChairNIP != "1001" {
		t.Errorf("LetterDefaults = %+v, %v", defaults, err)
	}

	// Nomor diterbitkan sistem: kasus lain mendapat nomor baru yang unik,
	// bukan memakai nomor manual dari form.
	second := e.report(reportSeed{suffix: "62", status: "DILAPORKAN", violation: "FISIK"})
	secondResult, err := svc.Assign(ctx, admin, second, input, "")
	if err != nil {
		t.Fatalf("penugasan kasus kedua: %v", err)
	}
	if secondResult.Letter == nil || secondResult.Letter.LetterNumber == number ||
		!autoNumber.MatchString(secondResult.Letter.LetterNumber) {
		t.Errorf("nomor surat kedua = %+v", secondResult.Letter)
	}
	if after := letterSeq(); after != seqBefore+2 {
		t.Errorf("nomor urut setelah surat kedua = %d, ingin %d", after, seqBefore+2)
	}

	// Anggota yang bukan Satgas aktif ditolak; nomor tidak ikut terpakai.
	other := e.report(reportSeed{suffix: "63", status: "DILAPORKAN", violation: "FISIK"})
	seqBeforeBad := letterSeq()
	bad := input
	badLetter := *input.Letter
	badLetter.Members = []cases.LetterMemberInput{{UserID: e.pejabat}}
	bad.Letter = &badLetter
	if _, err := svc.Assign(ctx, admin, other, bad, ""); appErrorOf(t, err).Status != http.StatusUnprocessableEntity {
		t.Errorf("pejabat sebagai anggota seharusnya ditolak: %v", err)
	}
	if after := letterSeq(); after != seqBeforeBad {
		t.Errorf("penugasan gagal membakar nomor: %d -> %d", seqBeforeBad, after)
	}

	// Kasus tanpa surat: 404, termasuk saat mengunggah.
	if _, err := svc.LatestLetter(ctx, admin, other); appErrorOf(t, err).Status != http.StatusNotFound {
		t.Errorf("LatestLetter tanpa surat: %v", err)
	}
	if _, err := svc.UploadSignedLetter(ctx, admin, other, signedPDF, "x.pdf", ""); appErrorOf(t, err).Status != http.StatusNotFound {
		t.Errorf("unggah tanpa surat: %v", err)
	}
}
