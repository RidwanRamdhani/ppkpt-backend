package review

import (
	"errors"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

func validMinutes() MinutesInput {
	person := MinutesPerson{
		Name: "Nama Pihak", Gender: "Perempuan", IDNumber: "1301000", Unit: "Informatika",
		Relation: "Rekan", Campus: "Telkom University", Phone: "0812", Birth: "Bandung, 1 Januari 2004",
	}
	accused := person
	// Hubungan dengan korban tidak dirender pada identitas terlapor.
	accused.Relation = ""
	return MinutesInput{
		Subject: "Pengaduan dugaan kekerasan",
		Reporter:  person,
		Accused:   []MinutesPerson{accused},
		Victims:   []MinutesPerson{person},
		Incidents: []MinutesIncident{{DateStart: "2025-01-10", Time: "19.00 WIB", Location: "Gedung A", Description: "Kejadian pertama"}},
		// catatan: Time/DateEnd opsional pada kejadian.
		ViolenceTypes: "Kekerasan seksual",
		EvidenceTypes: "Tautan (1)", EvidenceNote: "Rekaman percakapan",
		Efforts: "Melapor ke dosen wali", Expectation: "Ditindaklanjuti",
		ReporterName: "Nama Pihak", Author: "Petugas Satgas", Attachments: "Tidak ada lampiran",
		AcknowledgedBy: "Ketua Satgas",
	}
}

func cloneMinutes(in MinutesInput) MinutesInput {
	out := in
	out.Accused = append([]MinutesPerson(nil), in.Accused...)
	out.Victims = append([]MinutesPerson(nil), in.Victims...)
	out.Incidents = append([]MinutesIncident(nil), in.Incidents...)
	return out
}

func TestMinutesNormalizeIncidents(t *testing.T) {
	future := time.Now().In(deadline.Jakarta).AddDate(0, 0, 2).Format(dateLayout)
	tests := []struct {
		name   string
		mutate func(*MinutesInput)
		field  string
	}{
		{
			name:   "valid tanpa waktu dan tanggal akhir",
			mutate: func(in *MinutesInput) {},
		},
		{
			name:   "tanpa kejadian",
			mutate: func(in *MinutesInput) { in.Incidents = nil },
			field:  "incidents",
		},
		{
			name: "tanggal mulai tidak valid",
			mutate: func(in *MinutesInput) {
				in.Incidents[0].DateStart = "10-01-2025"
			},
			field: "incidents.0.date_start",
		},
		{
			name: "tanggal mulai di masa depan",
			mutate: func(in *MinutesInput) {
				in.Incidents[0].DateStart = future
			},
			field: "incidents.0.date_start",
		},
		{
			name: "tanggal akhir sebelum tanggal mulai",
			mutate: func(in *MinutesInput) {
				in.Incidents[0].DateEnd = "2025-01-09"
			},
			field: "incidents.0.date_end",
		},
		{
			name: "lokasi kosong",
			mutate: func(in *MinutesInput) {
				in.Incidents[0].Location = "  "
			},
			field: "incidents.0.location",
		},
		{
			name: "uraian kosong",
			mutate: func(in *MinutesInput) {
				in.Incidents[0].Description = ""
			},
			field: "incidents.0.description",
		},
		{
			name: "waktu berisi baris baru",
			mutate: func(in *MinutesInput) {
				in.Incidents[0].Time = "19.00\nWIB"
			},
			field: "incidents.0.time",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := cloneMinutes(validMinutes())
			tt.mutate(&in)
			clean, err := in.normalize()
			if tt.field == "" {
				if err != nil {
					t.Fatalf("seharusnya valid: %v", err)
				}
				if len(clean.Incidents) != 1 {
					t.Errorf("kejadian = %+v", clean.Incidents)
				}
				return
			}
			if err == nil {
				t.Fatal("seharusnya ditolak")
			}
			var appErr *httpx.AppError
			if !errors.As(err, &appErr) {
				t.Fatalf("galat bukan AppError: %v", err)
			}
			if appErr.Fields[tt.field] == "" {
				t.Errorf("galat isian %s tidak dilaporkan: %+v", tt.field, appErr.Fields)
			}
		})
	}
}

func TestMinutesToBAPDerivesIncidentFields(t *testing.T) {
	in := validMinutes()
	in.Incidents = []MinutesIncident{
		{DateStart: "2026-12-02", Time: "19.00 WIB", Location: "Gedung A", Description: "Kejadian pertama"},
		{DateStart: "2026-12-05", DateEnd: "2026-12-06", Location: "Gedung B", Description: "Kejadian kedua"},
	}
	bap := in.toBAP("20481735", "001/BAP/PPKPT/XII/2026")
	if bap.Number != "001/BAP/PPKPT/XII/2026" {
		t.Errorf("nomor = %q", bap.Number)
	}
	if bap.IncidentDate != "1. 2 Desember 2026\n2. 5 Desember 2026 – 6 Desember 2026" {
		t.Errorf("tanggal kejadian = %q", bap.IncidentDate)
	}
	if bap.IncidentLocation != "1. Gedung A\n2. Gedung B" {
		t.Errorf("lokasi kejadian = %q", bap.IncidentLocation)
	}
	if bap.IncidentTime != "1. 19.00 WIB\n2. -" {
		t.Errorf("waktu kejadian = %q", bap.IncidentTime)
	}
	if len(bap.Chronology) != 2 ||
		bap.Chronology[0].Time != "2 Desember 2026, 19.00 WIB" || bap.Chronology[0].Description != "Kejadian pertama" ||
		bap.Chronology[1].Time != "5 Desember 2026 – 6 Desember 2026" || bap.Chronology[1].Description != "Kejadian kedua" {
		t.Errorf("rincian kejadian = %+v", bap.Chronology)
	}

	// Satu kejadian tanpa waktu: baris waktu tetap dicetak "-" agar tidak kosong.
	single := validMinutes()
	single.Incidents = []MinutesIncident{{DateStart: "2026-12-02", Location: "Gedung A", Description: "Kejadian pertama"}}
	bap = single.toBAP("20481735", "002/BAP/PPKPT/XII/2026")
	if bap.IncidentDate != "2 Desember 2026" || bap.IncidentLocation != "Gedung A" ||
		bap.IncidentTime != "-" || bap.Chronology[0].Time != "2 Desember 2026" {
		t.Errorf("satu kejadian = %q %q %q %+v", bap.IncidentDate, bap.IncidentLocation, bap.IncidentTime, bap.Chronology)
	}
}
