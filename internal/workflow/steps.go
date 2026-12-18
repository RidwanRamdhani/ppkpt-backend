package workflow

// Tahap progress yang ditampilkan ke pengguna.
//
// Daftar ini adalah SATU-SATUNYA sumber kebenaran urutan tahap untuk progress
// bar (revisi #22/R4). Sebelumnya urutan diduplikasi di internal/report dan
// frontend, sehingga KEPUTUSAN tampil sebagai tahap 5 dari 6 dan bar tidak
// pernah 100% setelah putusan ditetapkan.
//
// Catatan desain:
//   - "Rekomendasi" (status REKOMENDASI) kini tampil sebagai tahap ke-5.
//   - "Keputusan" adalah tahap FINAL: KEPUTUSAN, PEMANTAUAN, dan SELESAI
//     semuanya berada di posisi 6 (100%). Penutupan kasus ditampilkan sebagai
//     badge, bukan tahap tambahan.
//   - "Verifikasi" tidak punya status tersendiri di state machine; statusnya
//     diturunkan dari ada/tidaknya baris verifikasi.

// Step adalah satu tahap progress.
type Step struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Order int    `json:"order"`
}

// State tahap pada progress.
const (
	StepDone    = "done"
	StepActive  = "active"
	StepPending = "pending"
	StepSkipped = "skipped"
)

var steps = []Step{
	{Key: "DITERIMA", Label: "Laporan diterima", Order: 1},
	{Key: "VERIFIKASI", Label: "Verifikasi", Order: 2},
	{Key: "PENELAAHAN", Label: "Penelaahan", Order: 3},
	{Key: "PEMERIKSAAN", Label: "Pemeriksaan", Order: 4},
	{Key: "REKOMENDASI", Label: "Rekomendasi", Order: 5},
	{Key: "KEPUTUSAN", Label: "Keputusan", Order: 6},
}

const finalStep = 6

// Steps mengembalikan salinan daftar tahap agar pemanggil tidak bisa
// mengubahnya.
func Steps() []Step {
	return append([]Step(nil), steps...)
}

// TotalSteps adalah jumlah tahap yang ditampilkan.
func TotalSteps() int { return len(steps) }

// FinalStep adalah posisi tahap final (Keputusan).
func FinalStep() int { return finalStep }

// StepIndex memetakan status ke posisi tahap 1..TotalSteps. Status yang tidak
// dikenal menghasilkan 0.
func StepIndex(s Status) int {
	switch s {
	case Dilaporkan, PerluDilengkapi:
		return 1
	case Penelaahan:
		return 3
	case Pemeriksaan:
		return 4
	case Rekomendasi:
		return 5
	case Keputusan, Pemantauan, Selesai:
		return finalStep
	default:
		return 0
	}
}

// IsFinal melaporkan apakah status sudah berada di tahap final (putusan
// ditetapkan atau setelahnya).
func IsFinal(s Status) bool {
	return s == Keputusan || s == Pemantauan || s == Selesai
}

// StatusLabel adalah label status yang aman ditampilkan (satu sumber untuk
// pelapor, petugas, dan frontend).
func StatusLabel(s Status) string {
	switch s {
	case Dilaporkan:
		return "Laporan diterima"
	case PerluDilengkapi:
		return "Perlu dilengkapi"
	case Penelaahan:
		return "Penelaahan"
	case Pemeriksaan:
		return "Pemeriksaan"
	case Rekomendasi:
		return "Rekomendasi"
	case Keputusan:
		return "Keputusan ditetapkan"
	case Pemantauan:
		return "Pemantauan"
	case Selesai:
		return "Selesai"
	default:
		return "Tidak diketahui"
	}
}

// ProgressStep adalah satu tahap beserta keadaannya.
type ProgressStep struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Order int    `json:"order"`
	State string `json:"state"`
}

// Progress adalah ringkasan kemajuan kasus untuk progress bar.
type Progress struct {
	CurrentStep int            `json:"current_step"`
	TotalStep   int            `json:"total_step"`
	Steps       []ProgressStep `json:"steps"`
	Finished    bool           `json:"finished"`
}

// BuildProgress menyusun progress dari status saat ini, kumpulan status yang
// pernah dilalui (dari status_history), dan apakah verifikasi sudah dicatat.
//
// Tahap yang lebih rendah dari tahap aktif ditandai done bila jejaknya ada dan
// skipped bila tidak — mis. jalur tidak terbukti (PENELAAHAN -> SELESAI)
// melewati Pemeriksaan/Rekomendasi sehingga bar tetap 100% tanpa terlihat
// macet.
func BuildProgress(status Status, visited map[Status]bool, verified bool) Progress {
	current := StepIndex(status)
	if current == 0 {
		current = 1
	}
	final := IsFinal(status)

	out := Progress{
		CurrentStep: current,
		TotalStep:   len(steps),
		Steps:       make([]ProgressStep, 0, len(steps)),
		Finished:    final,
	}

	for _, step := range steps {
		state := StepPending
		switch {
		case step.Order == current && final:
			state = StepDone
		case step.Order == current:
			state = StepActive
		case step.Order < current:
			state = StepDone
			if step.Order == 2 {
				if !verified {
					state = StepSkipped
				}
			} else if !stepVisited(step, visited) {
				state = StepSkipped
			}
		}
		out.Steps = append(out.Steps, ProgressStep{
			Key:   step.Key,
			Label: step.Label,
			Order: step.Order,
			State: state,
		})
	}
	return out
}

// stepVisited melaporkan apakah ada status pada riwayat yang memetakan ke tahap
// tersebut.
func stepVisited(step Step, visited map[Status]bool) bool {
	switch step.Order {
	case 1:
		return visited[Dilaporkan] || visited[PerluDilengkapi]
	case 3:
		return visited[Penelaahan]
	case 4:
		return visited[Pemeriksaan]
	case 5:
		return visited[Rekomendasi]
	case 6:
		return visited[Keputusan] || visited[Pemantauan] || visited[Selesai]
	default:
		return false
	}
}
