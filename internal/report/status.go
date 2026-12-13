package report

import (
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
)

// StatusView adalah SATU-SATUNYA data yang boleh dilihat pelapor (FR-14).
// Jangan menambahkan isi laporan, identitas pihak, bukti, atau catatan internal
// ke struct ini.
type StatusView struct {
	CaseNumber  string            `json:"case_number"`
	Stage       int               `json:"stage"` // posisi tahap 1..6 (lihat workflow.Steps)
	Status      string            `json:"status"`
	StatusLabel string            `json:"status_label"`
	Progress    workflow.Progress `json:"progress"`
	Deadline    *DeadlineView     `json:"deadline,omitempty"`

	NoteForReporter string `json:"note_for_reporter,omitempty"`
	CanComplete     bool   `json:"can_complete"`
}

// DeadlineView adalah batas waktu tahap berjalan yang aman ditampilkan.
type DeadlineView struct {
	DueAt    time.Time `json:"due_at"`
	DaysLeft int       `json:"days_left"` // negatif berarti sudah lewat
}

// PresentStatus membangun respons cek status. Fungsi murni agar mudah diuji dan
// agar tidak ada jalan bagi data internal untuk ikut terkirim.
//
// progress bersifat opsional: bila tidak diberikan, progress dibangun tanpa
// riwayat status (dipakai pengujian unit). Pemanggil di service selalu
// mengirimkan progress yang sudah dihitung dari status_history.
func PresentStatus(r Report, noteForReporter string, now time.Time, progress ...workflow.Progress) StatusView {
	if !r.Status.Valid() {
		return StatusView{
			CaseNumber:  r.CaseNumber,
			Status:      string(r.Status),
			StatusLabel: "Tidak diketahui",
		}
	}

	prog := workflow.BuildProgress(r.Status, nil, false)
	if len(progress) > 0 {
		prog = progress[0]
	}

	view := StatusView{
		CaseNumber:  r.CaseNumber,
		Stage:       prog.CurrentStep,
		Status:      string(r.Status),
		StatusLabel: workflow.StatusLabel(r.Status),
		Progress:    prog,
		CanComplete: r.Status == workflow.PerluDilengkapi,
	}

	if r.Status == workflow.PerluDilengkapi {
		view.NoteForReporter = noteForReporter
	}

	// Hanya tahap yang punya tenggat yang menampilkan batas waktu.
	var due *time.Time
	switch r.Status {
	case workflow.Penelaahan:
		due = r.ReviewDueAt
	case workflow.Pemeriksaan:
		due = r.ExamDueAt
	}
	if due != nil {
		view.Deadline = &DeadlineView{
			DueAt:    due.In(jakartaZone),
			DaysLeft: calendarDaysBetween(now, *due),
		}
	}

	return view
}

// calendarDaysBetween menghitung selisih hari kalender (WIB) tanpa terpengaruh
// jam. Hasil negatif berarti tenggat sudah lewat.
func calendarDaysBetween(now, due time.Time) int {
	nowDay := startOfDay(now.In(jakartaZone))
	dueDay := startOfDay(due.In(jakartaZone))
	return int(dueDay.Sub(nowDay).Hours() / 24)
}
