package review_test

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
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
	// Beberapa kejadian: tanggal dan lokasi dicantumkan semuanya, bernomor
	// sama dengan tabel rincian.
	if draft.IncidentDate != "1. 2 Desember 2026\n2. 5 Desember 2026" ||
		draft.IncidentLocation != "1. Gedung A\n2. Gedung B" || len(draft.Chronology) != 2 ||
		draft.IncidentTime != "1. 19.00 WIB\n2. -" || draft.Chronology[0].Time != "2 Desember 2026, 19.00 WIB" ||
		draft.Chronology[1].Description != "Kejadian kedua" || draft.SavedAt != nil {
		t.Errorf("kejadian = %q %q %+v", draft.IncidentDate, draft.IncidentLocation, draft.Chronology)
	}
	if draft.ViolenceTypes != "Kekerasan seksual" || draft.EvidenceTypes != "Tautan (1)" ||
		draft.EvidenceNote != "Rekaman percakapan" || draft.Author == "" {
		t.Errorf("draf lain = %+v", draft)
	}

	// Bukan PJ: ditolak.
	if _, err := e.svc.MinutesDraft(ctx, actorSatgas(e.satgasB), reportID, false); err == nil {
		t.Fatal("Satgas bukan PJ membuka draf berita acara")
	} else {
		appErrStatus(t, err, http.StatusForbidden)
	}

	draft.Number = "001/BAP/" + e.prefix
	draft.Reporter.Birth = "Bandung, 1 Januari 2004"
	draft.IncidentTime = "19.00 WIB"
	draft.Accused[0].Phone = "0812-terlapor"
	draft.Victims[0].Relation = "Rekan kerja terlapor"
	pdf, filename, err := e.svc.PreviewMinutes(ctx, pj, reportID, draft)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || !strings.HasPrefix(filename, "Berita-Acara-Pengaduan-") {
		t.Fatalf("PreviewMinutes: %q %v", filename, err)
	}

	// Validasi: karakter kontrol pada isian pendek ditolak.
	bad := draft
	bad.Number = "001\n002"
	if _, _, err := e.svc.PreviewMinutes(ctx, pj, reportID, bad); err == nil {
		t.Fatal("nomor dengan baris baru seharusnya ditolak")
	} else {
		appErrStatus(t, err, http.StatusUnprocessableEntity)
	}

	before := len(e.store.puts)
	result, err := e.svc.SaveMinutes(ctx, pj, reportID, draft, "203.0.113.5")
	if err != nil {
		t.Fatalf("SaveMinutes: %v", err)
	}
	if result.EvidenceID == 0 || result.SizeBytes != int64(len(pdf)) || len(e.store.puts) != before+1 {
		t.Fatalf("hasil simpan = %+v (puts %d -> %d)", result, before, len(e.store.puts))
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

	// Isian yang dilengkapi manual dipakai lagi pada draf berikutnya.
	again, err := e.svc.MinutesDraft(ctx, pj, reportID, false)
	if err != nil {
		t.Fatalf("MinutesDraft setelah simpan: %v", err)
	}
	if again.SavedAt == nil || again.Number != draft.Number || again.Accused[0].Phone != "0812-terlapor" ||
		again.Victims[0].Relation != "Rekan kerja terlapor" || again.Reporter.Birth != "Bandung, 1 Januari 2004" {
		t.Errorf("isian tersimpan = %+v", again)
	}
	fresh, err := e.svc.MinutesDraft(ctx, pj, reportID, true)
	if err != nil || fresh.SavedAt != nil || fresh.Number != "" {
		t.Errorf("draf fresh = %+v, %v", fresh, err)
	}

	// Tahap yang tidak boleh ditambah berkas.
	closed, _ := e.report(reportSeed{suffix: "62", status: "KEPUTUSAN", assigned: &e.satgasA})
	if _, err := e.svc.MinutesDraft(ctx, pj, closed, false); err == nil {
		t.Fatal("berita acara pada tahap KEPUTUSAN seharusnya ditolak")
	} else {
		appErrStatus(t, err, http.StatusConflict)
	}
}
