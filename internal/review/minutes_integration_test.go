package review_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/review"
)

func TestIntegrasiBeritaAcaraPengaduan(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	reportID, _ := e.report(reportSeed{suffix: "61", status: "PEMERIKSAAN", assigned: &e.satgasA})

	// Data pendukung draf: terlapor, kejadian, jenis kekerasan, tautan bukti.
	for _, stmt := range []string{
		`INSERT INTO parties (report_id, party_type, name, gender, id_number, faculty, program, institution, contact, birth_info)
		 VALUES ($1, 'TERLAPOR', 'Terlapor Uji', 'LAKI_LAKI', '1301000', 'Fakultas Informatika', 'S1 Informatika', 'Telkom University', '0811', 'Jakarta, 3 Maret 2000')`,
		`INSERT INTO incidents (report_id, date_start, description, location, time_info)
		 VALUES ($1, '2026-12-02', 'Kejadian pertama', 'Gedung A', '19.00 WIB')`,
		`INSERT INTO incidents (report_id, date_start, description, location)
		 VALUES ($1, '2026-12-05', 'Kejadian kedua', 'Gedung B')`,
		`INSERT INTO report_violations (report_id, violation_id) VALUES ($1, 'SEKSUAL')`,
		`INSERT INTO report_evidence_links (report_id, url, note) VALUES ($1, 'https://contoh.test/x', 'Rekaman percakapan')`,
	} {
		if _, err := e.pool.Exec(ctx, stmt, reportID); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	pj := actorSatgas(e.satgasA)
	year := time.Now().In(deadline.Jakarta).Year()
	autoNumber := regexp.MustCompile(fmt.Sprintf(`^\d{3,}/BAP/PPKPT/[IVX]+/%d$`, year))
	draft, err := e.svc.MinutesDraft(ctx, pj, reportID, false)
	if err != nil {
		t.Fatalf("MinutesDraft: %v", err)
	}
	if !strings.HasPrefix(draft.Reporter.Name, "Pelapor-") || draft.Reporter.Gender != "Perempuan" ||
		draft.Reporter.Relation == "" {
		t.Errorf("pelapor = %+v", draft.Reporter)
	}
	if len(draft.Accused) != 1 || draft.Accused[0].Name != "Terlapor Uji" ||
		draft.Accused[0].Unit != "S1 Informatika / Fakultas Informatika" ||
		draft.Accused[0].Birth != "Jakarta, 3 Maret 2000" || draft.Accused[0].Phone != "0811" {
		t.Errorf("terlapor = %+v", draft.Accused)
	}
	if len(draft.Victims) != 1 || !strings.HasPrefix(draft.Victims[0].Name, "Korban-") {
		t.Errorf("korban = %+v", draft.Victims)
	}
	// Kejadian diteruskan terstruktur seperti form pelaporan (bukan teks
	// turunan template).
	if len(draft.Incidents) != 2 ||
		draft.Incidents[0].DateStart != "2026-12-02" || draft.Incidents[0].DateEnd != "" ||
		draft.Incidents[0].Time != "19.00 WIB" || draft.Incidents[0].Location != "Gedung A" ||
		draft.Incidents[0].Description != "Kejadian pertama" ||
		draft.Incidents[1].DateStart != "2026-12-05" || draft.Incidents[1].Time != "" ||
		draft.Incidents[1].Location != "Gedung B" || draft.Incidents[1].Description != "Kejadian kedua" ||
		draft.SavedAt != nil {
		t.Errorf("kejadian = %+v", draft.Incidents)
	}
	if draft.ViolenceTypes != "Kekerasan seksual" || draft.EvidenceTypes != "Tautan (1)" ||
		draft.EvidenceNote != "Rekaman percakapan" || draft.Author == "" {
		t.Errorf("draf lain = %+v", draft)
	}
	if draft.Subject != "Pengaduan dugaan kekerasan (kasus "+e.prefix+"61)" {
		t.Errorf("perihal = %q", draft.Subject)
	}

	// Bukan PJ: ditolak.
	if _, err := e.svc.MinutesDraft(ctx, actorSatgas(e.satgasB), reportID, false); err == nil {
		t.Fatal("Satgas bukan PJ membuka draf berita acara")
	} else {
		appErrStatus(t, err, http.StatusForbidden)
	}

	// Seluruh isian wajib; draf yang belum dilengkapi ditolak dengan pesan
	// per isian.
	if _, _, err := e.svc.PreviewMinutes(ctx, pj, reportID, draft); err == nil {
		t.Fatal("draf belum lengkap seharusnya ditolak")
	} else {
		appErrStatus(t, err, http.StatusUnprocessableEntity)
		var appErr *httpx.AppError
		if !errors.As(err, &appErr) {
			t.Fatalf("galat bukan AppError: %v", err)
		}
		for _, field := range []string{"reporter.phone", "victims.0.phone", "attachments", "efforts", "expectation", "acknowledged_by"} {
			if appErr.Fields[field] == "" {
				t.Errorf("galat isian %s tidak dilaporkan: %+v", field, appErr.Fields)
			}
		}
	}

	draft.Reporter.IDNumber = "1301000001"
	draft.Reporter.Unit = "S1 Informatika / Fakultas Informatika"
	draft.Reporter.Phone = "0812-pelapor"
	draft.Reporter.Birth = "Bandung, 1 Januari 2004"
	draft.Accused[0].Phone = "0812-terlapor"
	draft.Victims[0].IDNumber = "1301000002"
	draft.Victims[0].Unit = "S1 Informatika / Fakultas Informatika"
	draft.Victims[0].Phone = "0812-korban"
	draft.Victims[0].Birth = "Bogor, 2 Februari 2004"
	draft.Victims[0].Relation = "Rekan kerja terlapor"
	draft.Efforts = "Melapor ke pembimbing akademik"
	draft.Expectation = "Penanganan sesuai prosedur"
	draft.Attachments = "Tidak ada lampiran"
	draft.AcknowledgedBy = "Ketua Satgas Uji"
	pdf, filename, err := e.svc.PreviewMinutes(ctx, pj, reportID, draft)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || !strings.HasPrefix(filename, "Berita-Acara-Pengaduan-") {
		t.Fatalf("PreviewMinutes: %q %v", filename, err)
	}

	// Pihak yang dihubungi hanya wajib bila "sudah melapor ke pihak lain".
	elsewhere := draft
	elsewhere.ReportedElsewhere = true
	elsewhere.ReportedTo = ""
	if _, _, err := e.svc.PreviewMinutes(ctx, pj, reportID, elsewhere); err == nil {
		t.Fatal("sudah melapor tanpa pihak yang dihubungi seharusnya ditolak")
	} else {
		var appErr *httpx.AppError
		if !errors.As(err, &appErr) || appErr.Fields["reported_to"] == "" {
			t.Errorf("galat reported_to tidak dilaporkan: %v", err)
		}
	}

	// Validasi: karakter kontrol pada isian pendek ditolak.
	bad := draft
	bad.AcknowledgedBy = "Ketua\nSatgas"
	if _, _, err := e.svc.PreviewMinutes(ctx, pj, reportID, bad); err == nil {
		t.Fatal("nama dengan baris baru seharusnya ditolak")
	} else {
		appErrStatus(t, err, http.StatusUnprocessableEntity)
	}

	// Validasi kejadian: tanggal mulai di masa depan ditolak per kejadian.
	futureIncident := draft
	futureIncident.Incidents = append([]review.MinutesIncident(nil), draft.Incidents...)
	futureIncident.Incidents[0].DateStart = "2999-01-01"
	if _, _, err := e.svc.PreviewMinutes(ctx, pj, reportID, futureIncident); err == nil {
		t.Fatal("tanggal kejadian di masa depan seharusnya ditolak")
	} else {
		var appErr *httpx.AppError
		if !errors.As(err, &appErr) || appErr.Fields["incidents.0.date_start"] == "" {
			t.Errorf("galat incidents.0.date_start tidak dilaporkan: %v", err)
		}
	}

	before := len(e.store.puts)
	result, err := e.svc.SaveMinutes(ctx, pj, reportID, draft, "203.0.113.5")
	if err != nil {
		t.Fatalf("SaveMinutes: %v", err)
	}
	if result.EvidenceID == 0 || result.SizeBytes <= 0 || len(e.store.puts) != before+1 {
		t.Fatalf("hasil simpan = %+v (puts %d -> %d)", result, before, len(e.store.puts))
	}
	if !autoNumber.MatchString(result.LetterNumber) {
		t.Errorf("nomor berita acara = %q", result.LetterNumber)
	}
	var registered string
	if err := e.pool.QueryRow(ctx, `SELECT letter_number FROM bap_letters WHERE evidence_id = $1`, result.EvidenceID).Scan(&registered); err != nil || registered != result.LetterNumber {
		t.Errorf("registry bap_letters = %q (%v), ingin %q", registered, err, result.LetterNumber)
	}
	var category, mime string
	if err := e.pool.QueryRow(ctx, `SELECT category, mime_type FROM evidences WHERE id = $1`, result.EvidenceID).Scan(&category, &mime); err != nil {
		t.Fatal(err)
	}
	if category != "BAI" || mime != "application/pdf" {
		t.Errorf("berkas tersimpan = %s %s", category, mime)
	}
	if got := e.auditCount("MINUTES_GENERATED", reportID); got != 1 {
		t.Errorf("audit MINUTES_GENERATED = %d", got)
	}
	// Setiap simpan berita acara menerbitkan nomor baru (tidak memakai ulang).
	second, err := e.svc.SaveMinutes(ctx, pj, reportID, draft, "203.0.113.5")
	if err != nil {
		t.Fatalf("SaveMinutes kedua: %v", err)
	}
	if second.LetterNumber == result.LetterNumber || !autoNumber.MatchString(second.LetterNumber) {
		t.Errorf("nomor berita acara kedua = %q (pertama %q)", second.LetterNumber, result.LetterNumber)
	}
	if got := e.auditCount("MINUTES_GENERATED", reportID); got != 2 {
		t.Errorf("audit MINUTES_GENERATED setelah simpan kedua = %d", got)
	}

	// Isian yang dilengkapi manual dipakai lagi pada draf berikutnya.
	again, err := e.svc.MinutesDraft(ctx, pj, reportID, false)
	if err != nil {
		t.Fatalf("MinutesDraft setelah simpan: %v", err)
	}
	if again.SavedAt == nil || again.Accused[0].Phone != "0812-terlapor" ||
		again.Victims[0].Relation != "Rekan kerja terlapor" || again.Reporter.Birth != "Bandung, 1 Januari 2004" ||
		len(again.Incidents) != 2 || again.Incidents[0].Location != "Gedung A" || again.Incidents[1].Description != "Kejadian kedua" {
		t.Errorf("isian tersimpan = %+v", again)
	}
	fresh, err := e.svc.MinutesDraft(ctx, pj, reportID, true)
	if err != nil || fresh.SavedAt != nil {
		t.Errorf("draf fresh = %+v, %v", fresh, err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO case_minutes_drafts (report_id, data, updated_by, updated_at)
		VALUES ($1, '{"number":"999","incident_date":"2 Desember 2026","chronology":[]}', $2, now())
		ON CONFLICT (report_id) DO UPDATE SET data = EXCLUDED.data`,
		reportID, e.satgasA); err != nil {
		t.Fatalf("tulis isian lama: %v", err)
	}
	// Isian lama (format sebelum kejadian terstruktur) diabaikan; draf disusun
	// ulang dari data kasus.
	if legacy, err := e.svc.MinutesDraft(ctx, pj, reportID, false); err != nil || legacy.SavedAt != nil {
		t.Errorf("draf isian lama = %+v, %v", legacy, err)
	}

	// Tahap yang tidak boleh ditambah berkas.
	closed, _ := e.report(reportSeed{suffix: "62", status: "KEPUTUSAN", assigned: &e.satgasA})
	if _, err := e.svc.MinutesDraft(ctx, pj, closed, false); err == nil {
		t.Fatal("berita acara pada tahap KEPUTUSAN seharusnya ditolak")
	} else {
		appErrStatus(t, err, http.StatusConflict)
	}
}
