package workflow_test

import (
	"testing"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
)

// TestProgressKeputusanIsFinal adalah tes reproduksi bug #22: setelah putusan
// ditetapkan progress harus 100% (current_step == total_step), bukan 5 dari 6.
func TestProgressKeputusanIsFinal(t *testing.T) {
	visited := map[workflow.Status]bool{
		workflow.Dilaporkan:  true,
		workflow.Penelaahan:  true,
		workflow.Pemeriksaan: true,
		workflow.Rekomendasi: true,
		workflow.Keputusan:   true,
	}
	progress := workflow.BuildProgress(workflow.Keputusan, visited, true)

	if progress.CurrentStep != progress.TotalStep {
		t.Fatalf("current_step = %d, ingin %d (progress 100%%)",
			progress.CurrentStep, progress.TotalStep)
	}
	if !progress.Finished {
		t.Error("progress belum ditandai selesai setelah putusan ditetapkan")
	}
	for _, step := range progress.Steps {
		if step.State != workflow.StepDone {
			t.Errorf("tahap %s state = %q, ingin done", step.Key, step.State)
		}
	}
}

// TestProgressMarksSkippedSteps memastikan jalur tidak terbukti yang melompati
// pemeriksaan/rekomendasi menandai tahap tersebut skipped, bukan macet.
func TestProgressMarksSkippedSteps(t *testing.T) {
	visited := map[workflow.Status]bool{
		workflow.Dilaporkan: true,
		workflow.Penelaahan: true,
		workflow.Selesai:    true,
	}
	progress := workflow.BuildProgress(workflow.Selesai, visited, true)

	states := make(map[string]string, len(progress.Steps))
	for _, step := range progress.Steps {
		states[step.Key] = step.State
	}
	if states["PEMERIKSAAN"] != workflow.StepSkipped {
		t.Errorf("PEMERIKSAAN = %q, ingin skipped", states["PEMERIKSAAN"])
	}
	if states["REKOMENDASI"] != workflow.StepSkipped {
		t.Errorf("REKOMENDASI = %q, ingin skipped", states["REKOMENDASI"])
	}
	if states["KEPUTUSAN"] != workflow.StepDone {
		t.Errorf("KEPUTUSAN = %q, ingin done", states["KEPUTUSAN"])
	}
	if progress.CurrentStep != progress.TotalStep {
		t.Errorf("kasus selesai tidak 100%%: %d/%d", progress.CurrentStep, progress.TotalStep)
	}
}

// TestProgressVerifikasiSkipped memastikan tahap verifikasi ditandai skipped
// bila tidak ada jejak verifikasi (mis. data lama).
func TestProgressVerifikasiSkipped(t *testing.T) {
	progress := workflow.BuildProgress(workflow.Pemeriksaan, map[workflow.Status]bool{
		workflow.Dilaporkan:  true,
		workflow.Penelaahan:  true,
		workflow.Pemeriksaan: true,
	}, false)

	if progress.Steps[1].State != workflow.StepSkipped {
		t.Errorf("VERIFIKASI = %q, ingin skipped", progress.Steps[1].State)
	}
	if progress.Steps[3].State != workflow.StepActive {
		t.Errorf("PEMERIKSAAN = %q, ingin active", progress.Steps[3].State)
	}
}
