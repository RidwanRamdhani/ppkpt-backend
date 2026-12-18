package main

import (
	"math/rand"
	"regexp"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
)

func TestSeedStatusPathsMengikutiStateMachine(t *testing.T) {
	for status, path := range seedStatusPaths {
		if len(path) == 0 || path[len(path)-1] != status {
			t.Errorf("path %s = %v, harus berakhir di status itu sendiri", status, path)
			continue
		}
		for i := 1; i < len(path); i++ {
			if !workflow.CanTransition(workflow.Status(path[i-1]), workflow.Status(path[i])) {
				t.Errorf("path %s: transisi %s -> %s tidak sah", status, path[i-1], path[i])
			}
		}
	}
}

func TestSeedHistoryTimesMonotonDanDalamRentang(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, deadline.Jakarta)
	createdAt := now.AddDate(0, 0, -10)
	path := seedStatusPaths["SELESAI"]

	rng := rand.New(rand.NewSource(42)) //nolint:gosec // data uji deterministik
	times := seedHistoryTimes(rng, createdAt, now, path)

	if len(times) != len(path) {
		t.Fatalf("jumlah waktu = %d, ingin %d", len(times), len(path))
	}
	if !times[0].Equal(createdAt) {
		t.Errorf("waktu pertama = %v, ingin %v", times[0], createdAt)
	}
	for i := 1; i < len(times); i++ {
		if !times[i].After(times[i-1]) {
			t.Errorf("waktu %d (%v) tidak setelah waktu %d (%v)", i, times[i], i-1, times[i-1])
		}
		if times[i].After(now) {
			t.Errorf("waktu %d (%v) melewati now", i, times[i])
		}
	}
}

func TestRandomCaseNumberDelapanDigit(t *testing.T) {
	pattern := regexp.MustCompile(`^[0-9]{8}$`)
	rng := rand.New(rand.NewSource(7)) //nolint:gosec // data uji deterministik
	for i := 0; i < 100; i++ {
		number := randomCaseNumber(rng)
		if !pattern.MatchString(number) {
			t.Fatalf("nomor kasus %q bukan 8 digit", number)
		}
	}
}

func TestPickWeightedMenghormatiBobotNol(t *testing.T) {
	rng := rand.New(rand.NewSource(3)) //nolint:gosec // data uji deterministik
	for i := 0; i < 200; i++ {
		got := pickWeighted(rng, []int{1, 0, 1})
		if got == 1 {
			t.Fatal("indeks berbobot nol tidak boleh terpilih")
		}
	}
	if got := pickWeighted(rng, []int{0, 0}); got != 1 {
		t.Fatalf("semua bobot nol = %d, ingin indeks terakhir", got)
	}
}

func TestNewSeedReportKonsisten(t *testing.T) {
	now := time.Date(2026, time.November, 29, 12, 0, 0, 0, deadline.Jakarta)
	satgas := []int64{7, 8}
	rng := rand.New(rand.NewSource(11)) //nolint:gosec // data uji deterministik

	for i := 0; i < 100; i++ {
		report := newSeedReport(rng, now, satgas, true)
		if _, ok := seedStatusPaths[report.status]; !ok {
			t.Fatalf("status %q tidak dikenal", report.status)
		}
		if len(report.history) != len(seedStatusPaths[report.status]) {
			t.Fatalf("riwayat %d baris, ingin %d", len(report.history), len(seedStatusPaths[report.status]))
		}
		if report.createdAt.After(now) {
			t.Fatalf("created_at %v melewati now", report.createdAt)
		}
		switch report.status {
		case "PENELAAHAN":
			if report.reviewDue == nil {
				t.Fatal("kasus PENELAAHAN harus punya review_due_at")
			}
		case "PEMERIKSAAN":
			if report.examDue == nil {
				t.Fatal("kasus PEMERIKSAAN harus punya exam_due_at")
			}
		}
	}
}
