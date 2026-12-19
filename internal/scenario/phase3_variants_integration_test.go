package scenario_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/analysis"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/cases"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/decision"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/evidence"
	"github.com/jackc/pgx/v5/pgxpool"
)

type variantEnv struct {
	t       *testing.T
	pool    *pgxpool.Pool
	prefix  string
	satgas  int64
	pejabat int64
	auditor *audit.Service
	evSvc   *evidence.Service
	logger  *slog.Logger
}

func newVariantEnv(t *testing.T, suffix string) *variantEnv {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL tidak diisi; tes integrasi dilewati")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("koneksi: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	auditor := audit.NewService()
	store := newFakeStore()
	prefix := fmt.Sprintf("%07d", time.Now().UnixNano()%10_000_000)
	env := &variantEnv{
		t:       t,
		pool:    pool,
		prefix:  prefix,
		auditor: auditor,
		evSvc:   evidence.NewService(store, auditor, logger, evidence.Options{MaxUploadBytes: 1 << 20, MaxFiles: 5}),
		logger:  logger,
	}
	env.satgas = scenarioUser(t, pool, prefix, "satgas"+suffix, auth.RoleSatgas)
	env.pejabat = scenarioUser(t, pool, prefix, "pejabat"+suffix, auth.RolePejabat)
	return env
}

// report menyiapkan kasus PEMERIKSAAN dengan satu TERLAPOR MAHASISWA, satu
// sesi, dan satu BAI agar kesimpulan dapat diuji tanpa mengulang alur intake.
func (e *variantEnv) report(suffix string) (int64, int64) {
	e.t.Helper()
	ctx := context.Background()
	caseNumber := fmt.Sprintf("%07d%s", time.Now().UnixNano()%10_000_000, suffix)
	var reportID int64
	if err := e.pool.QueryRow(ctx, `
		INSERT INTO reports
			(case_number, pin_hash, channel, status, reporter_is_victim, chronology, assigned_to)
		VALUES ($1, 'x', 'HOTLINE', 'PEMERIKSAAN', TRUE, 'Kronologi varian', $2)
		RETURNING id`, caseNumber, e.satgas,
	).Scan(&reportID); err != nil {
		e.t.Fatalf("buat laporan varian: %v", err)
	}
	e.t.Cleanup(func() { cleanupReport(e.t, e.pool, caseNumber) })

	var partyID int64
	if err := e.pool.QueryRow(ctx, `
		INSERT INTO parties (report_id, party_type, name, category)
		VALUES ($1, 'TERLAPOR', 'Terlapor Varian', 'MAHASISWA')
		RETURNING id`, reportID,
	).Scan(&partyID); err != nil {
		e.t.Fatalf("buat terlapor varian: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO examination_sessions (report_id, examiner_id, session_date, summary)
		VALUES ($1, $2, CURRENT_DATE, 'Sesi varian')`, reportID, e.satgas); err != nil {
		e.t.Fatalf("buat sesi varian: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO evidences
			(report_id, category, original_name, stored_name, mime_type, size_bytes, uploaded_by)
		VALUES ($1, 'BAI', 'bai.pdf', $2, 'application/pdf', 4, $3)`,
		reportID, fmt.Sprintf("variant-%s-%d-bai", e.prefix, reportID), e.satgas); err != nil {
		e.t.Fatalf("buat BAI varian: %v", err)
	}
	return reportID, partyID
}

// TestIntegrasiVarianTidakTerbuktiTidakAdaSanksiPPKPT membuktikan jalur (a):
// terlapor TIDAK_TERBUKTI tidak menampilkan sanksi PPKPT, rekomendasi
// pemulihan terlapor (master R01-R03) dicatat pada analisis per terlapor, dan
// kesimpulan tingkat kasus tidak memiliki followup (R24).
func TestIntegrasiVarianTidakTerbuktiTidakAdaSanksiPPKPT(t *testing.T) {
	e := newVariantEnv(t, "a")
	ctx := context.Background()
	reportID, partyID := e.report("1")

	analysisSvc := analysis.NewService(e.pool, e.auditor, e.logger)
	saved, err := analysisSvc.SaveAnalysis(ctx, analysis.Actor{UserID: e.satgas, Role: auth.RoleSatgas}, reportID,
		analysis.AnalysisRequest{
			PartyID:          partyID,
			Outcome:          analysis.OutcomeTidakTerbukti,
			Track:            analysis.TrackPPKPT,
			ViolationID:      "FISIK",
			DeliberationNote: "Keterangan saksi tidak cukup.",
			FollowupIDs:      []string{"R01", "R02", "R03"},
		}, scenarioIP)
	if err != nil {
		t.Fatalf("SaveAnalysis TIDAK_TERBUKTI: %v", err)
	}
	if saved.Sanction != nil || saved.SanctionID != "" {
		t.Fatalf("kasus tidak terbukti menampilkan sanksi: %+v", saved)
	}

	decisionSvc := decision.NewService(e.pool, e.evSvc, e.auditor, nil, e.logger)
	satgasActor := decision.Actor{UserID: e.satgas, Role: auth.RoleSatgas}
	conclusion, err := decisionSvc.SaveConclusion(ctx, satgasActor, reportID, decision.ConclusionRequest{
		Summary: "Tidak cukup bukti.",
	}, scenarioIP)
	if err != nil {
		t.Fatalf("SaveConclusion: %v", err)
	}
	// R26: hasil kesimpulan diturunkan dari agregat analisis (semua TIDAK_TERBUKTI).
	if conclusion.Result != "TIDAK_TERBUKTI" {
		t.Fatalf("result = %q, ingin TIDAK_TERBUKTI", conclusion.Result)
	}
	if _, err := decisionSvc.SubmitConclusion(ctx, satgasActor, reportID, scenarioIP); err != nil {
		t.Fatalf("SubmitConclusion: %v", err)
	}

	view, err := decisionSvc.ViewDecision(ctx, decision.Actor{UserID: e.pejabat, Role: auth.RolePejabat}, reportID, scenarioIP)
	if err != nil {
		t.Fatalf("ViewDecision REKOMENDASI: %v", err)
	}
	if len(view.Analyses) != 1 || view.Analyses[0].Outcome != "TIDAK_TERBUKTI" || view.Analyses[0].Sanction != nil {
		t.Fatalf("analisis proyeksi pejabat = %+v", view.Analyses)
	}
	// R24: pemulihan terlapor R01–R03 ada di analisis per terlapor; kesimpulan
	// tingkat kasus tidak memuat followup untuk TIDAK_TERBUKTI.
	if len(view.Analyses[0].Followups) != 3 {
		t.Fatalf("followup analisis per terlapor = %+v", view.Analyses[0].Followups)
	}
	for _, followup := range view.Analyses[0].Followups {
		if followup.Label == "" || followup.Outcome != "TIDAK_TERBUKTI" {
			t.Errorf("followup master analisis tidak lengkap: %+v", followup)
		}
	}
	if len(view.Conclusion.Recommendations) != 0 {
		t.Fatalf("rekomendasi tingkat kasus tidak terbukti seharusnya kosong: %+v", view.Conclusion.Recommendations)
	}

	pejabatActor := decision.Actor{UserID: e.pejabat, Role: auth.RolePejabat}
	if _, err := decisionSvc.RecordDecision(ctx, pejabatActor, reportID, decision.DecisionRequest{
		DecisionType: "TIDAK_TERBUKTI", DecidedAt: todayWIB(),
	}, scenarioIP); err != nil {
		t.Fatalf("RecordDecision: %v", err)
	}
	delivery, err := decisionSvc.RecordDelivery(ctx, satgasActor, reportID, decision.DeliveryRequest{
		DeliveredTo: "Terlapor", DeliveredAt: todayWIB(), NameRestored: true,
	}, scenarioIP)
	if err != nil {
		t.Fatalf("RecordDelivery: %v", err)
	}
	if delivery.Status != "KEPUTUSAN" {
		t.Fatalf("status setelah penyampaian = %q, ingin KEPUTUSAN", delivery.Status)
	}
	if _, err := decisionSvc.CloseCase(ctx, satgasActor, reportID, scenarioIP); err != nil {
		t.Fatalf("CloseCase: %v", err)
	}
	closedView, err := decisionSvc.ViewDecision(ctx, pejabatActor, reportID, scenarioIP)
	if err != nil {
		t.Fatalf("ViewDecision setelah selesai (read-only): %v", err)
	}
	if closedView.Status != "SELESAI" || closedView.Decision == nil {
		t.Fatalf("ringkasan setelah selesai = %+v", closedView)
	}

	casesSvc := cases.NewService(e.pool, e.evSvc, e.auditor, nil, e.logger, cases.Options{})
	detail, err := casesSvc.Detail(ctx, cases.Actor{UserID: e.satgas, Role: auth.RoleSatgas}, reportID, scenarioIP)
	if err != nil {
		t.Fatalf("Detail kasus: %v", err)
	}
	satgasDetail := detail.(*cases.SatgasDetail)
	if !satgasDetail.Progress.Finished || satgasDetail.Progress.CurrentStep != satgasDetail.Progress.TotalStep {
		t.Errorf("progress kasus selesai = %+v, ingin 100%%", satgasDetail.Progress)
	}
	if len(satgasDetail.Analyses) != 1 {
		t.Errorf("detail Satgas tidak memuat analisis: %+v", satgasDetail.Analyses)
	}
}

// TestIntegrasiVarianKodeEtikTerpisah membuktikan jalur (b): analisis Kode
// Etik terpisah dari PPKPT dan memakai pasal/regulasi etik.
func TestIntegrasiVarianKodeEtikTerpisah(t *testing.T) {
	e := newVariantEnv(t, "b")
	ctx := context.Background()
	reportID, partyID := e.report("2")

	analysisSvc := analysis.NewService(e.pool, e.auditor, e.logger)
	view, err := analysisSvc.SaveAnalysis(ctx, analysis.Actor{UserID: e.satgas, Role: auth.RoleSatgas}, reportID,
		analysis.AnalysisRequest{
			PartyID:           partyID,
			Outcome:           analysis.OutcomeTerbukti,
			Track:             analysis.TrackKodeEtik,
			EthicsViolationID: "E01",
			SanctionID:        "S023",
			DeliberationNote:  "Pelanggaran kode etik terbukti.",
			FollowupIDs:       []string{"R04"},
		}, scenarioIP)
	if err != nil {
		t.Fatalf("SaveAnalysis KODE_ETIK: %v", err)
	}
	if view.Track != "KODE_ETIK" || view.ViolationID != "" || view.EthicsViolationID != "E01" {
		t.Fatalf("jalur tidak terpisah: %+v", view)
	}
	if view.LegalBasis == nil || view.LegalBasis.RegulationID != "TELU_ETIK_MHS" || view.MasterVersionID != "TELU_ETIK_MHS_V1" {
		t.Fatalf("dasar hukum etik = %+v versi %q", view.LegalBasis, view.MasterVersionID)
	}

	decisionSvc := decision.NewService(e.pool, e.evSvc, e.auditor, nil, e.logger)
	satgasActor := decision.Actor{UserID: e.satgas, Role: auth.RoleSatgas}
	conclusion, err := decisionSvc.SaveConclusion(ctx, satgasActor, reportID, decision.ConclusionRequest{
		Summary:         "Pelanggaran kode etik terbukti.",
		Recommendations: []decision.RecommendationRequest{{FollowupID: "R05"}},
	}, scenarioIP)
	if err != nil {
		t.Fatalf("SaveConclusion etik: %v", err)
	}
	if conclusion.Result != "TERBUKTI" {
		t.Fatalf("result = %q, ingin TERBUKTI", conclusion.Result)
	}
	if _, err := decisionSvc.SubmitConclusion(ctx, satgasActor, reportID, scenarioIP); err != nil {
		t.Fatalf("SubmitConclusion etik: %v", err)
	}
	decisionView, err := decisionSvc.ViewDecision(ctx, decision.Actor{UserID: e.pejabat, Role: auth.RolePejabat}, reportID, scenarioIP)
	if err != nil {
		t.Fatalf("ViewDecision etik: %v", err)
	}
	if len(decisionView.Analyses) != 1 || decisionView.Analyses[0].Track != "KODE_ETIK" {
		t.Fatalf("proyeksi analisis etik = %+v", decisionView.Analyses)
	}
}
