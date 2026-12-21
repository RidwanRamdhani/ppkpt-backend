package analysis_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/analysis"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

type integrationEnv struct {
	t       *testing.T
	pool    *pgxpool.Pool
	svc     *analysis.Service
	prefix  string
	seq     int
	satgasA int64
	satgasB int64
}

func newIntegrationEnv(t *testing.T) *integrationEnv {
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
	prefix := fmt.Sprintf("%06d", time.Now().UnixNano()%1_000_000)
	cleanupReports(t, pool, prefix)
	t.Cleanup(func() { cleanupReports(t, pool, prefix) })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	env := &integrationEnv{
		t:      t,
		pool:   pool,
		prefix: prefix,
		svc:    analysis.NewService(pool, audit.NewService(), logger),
	}
	env.satgasA = env.user("satgas_a")
	env.satgasB = env.user("satgas_b")
	return env
}

func (e *integrationEnv) user(label string) int64 {
	e.t.Helper()
	username := fmt.Sprintf("test_analysis_%s_%s", e.prefix, label)
	var id int64
	err := e.pool.QueryRow(context.Background(), `
		INSERT INTO users (name, username, email, password_hash, role, is_active, must_change_password)
		VALUES ($1, $2, $3, 'x', 'SATGAS', TRUE, FALSE)
		ON CONFLICT (username) DO UPDATE SET name = EXCLUDED.name
		RETURNING id`,
		"Petugas "+label, username, username+"@test.local",
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("buat user %s: %v", label, err)
	}
	return id
}

func cleanupReports(t *testing.T, pool *pgxpool.Pool, prefix string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`DELETE FROM reports WHERE case_number LIKE $1`, prefix+"%"); err != nil {
		t.Logf("bersihkan laporan uji gagal (abaikan): %v", err)
	}
}

// report membuat kasus dengan satu TERLAPOR MAHASISWA dan satu KORBAN.
func (e *integrationEnv) report(status string, assigned int64) (int64, int64) {
	e.t.Helper()
	e.seq++
	ctx := context.Background()
	var id int64
	if err := e.pool.QueryRow(ctx, `
		INSERT INTO reports
			(case_number, pin_hash, channel, status, reporter_is_victim, chronology, assigned_to)
		VALUES ($1, 'x', 'HOTLINE', $2, TRUE, 'Kronologi uji', $3)
		RETURNING id`,
		fmt.Sprintf("%s%02d", e.prefix, e.seq), status, assigned,
	).Scan(&id); err != nil {
		e.t.Fatalf("buat laporan: %v", err)
	}
	var terlaporID int64
	if err := e.pool.QueryRow(ctx, `
		INSERT INTO parties (report_id, party_type, name, category)
		VALUES ($1, 'TERLAPOR', 'Terlapor Uji', 'MAHASISWA')
		RETURNING id`, id,
	).Scan(&terlaporID); err != nil {
		e.t.Fatalf("buat terlapor: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO parties (report_id, party_type, name, category)
		VALUES ($1, 'KORBAN', 'Korban Uji', 'MAHASISWA')`, id); err != nil {
		e.t.Fatalf("buat korban: %v", err)
	}
	return id, terlaporID
}

func (e *integrationEnv) addTerlapor(reportID int64) int64 {
	e.t.Helper()
	var id int64
	if err := e.pool.QueryRow(context.Background(), `
		INSERT INTO parties (report_id, party_type, name, category)
		VALUES ($1, 'TERLAPOR', 'Terlapor Kedua', 'MAHASISWA')
		RETURNING id`, reportID,
	).Scan(&id); err != nil {
		e.t.Fatalf("buat terlapor kedua: %v", err)
	}
	return id
}

func (e *integrationEnv) auditCount(reportID int64, action string) int {
	e.t.Helper()
	var count int
	if err := e.pool.QueryRow(context.Background(), `
		SELECT count(*) FROM audit_logs
		WHERE entity = 'report' AND entity_id = $1 AND action::text = $2`,
		reportID, action,
	).Scan(&count); err != nil {
		e.t.Fatalf("hitung audit %s: %v", action, err)
	}
	return count
}

func appErrStatus(t *testing.T, err error, want int) {
	t.Helper()
	if err == nil {
		t.Fatalf("ingin error %d, dapat nil", want)
	}
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("error bukan AppError: %v", err)
	}
	if appErr.Status != want {
		t.Fatalf("status AppError = %d (%s), ingin %d", appErr.Status, appErr.Message, want)
	}
}

func satgasActor(id int64) analysis.Actor {
	return analysis.Actor{UserID: id, Role: auth.RoleSatgas}
}

func validAnalysis(partyID int64) analysis.AnalysisRequest {
	return analysis.AnalysisRequest{
		PartyID:          partyID,
		Outcome:          analysis.OutcomeTerbukti,
		Track:            analysis.TrackPPKPT,
		ViolationIDs:     []string{"SEKSUAL"},
		SanctionID:       "S006",
		DeliberationNote: "Musyawarah Satgas 18 Des.",
		Factors: []analysis.FactorRequest{
			{FactorID: "AGGRAVATING_03", EvidenceNote: "BAI hal. 3"},
		},
		FollowupIDs: []string{"R04"},
	}
}

func TestIntegrationSaveAnalysisUpsertDanProyeksi(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	reportID, partyID := e.report("PEMERIKSAAN", e.satgasA)

	view, err := e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID,
		validAnalysis(partyID), "203.0.113.9")
	if err != nil {
		t.Fatalf("SaveAnalysis: %v", err)
	}
	if view.PartyID != partyID || view.Outcome != "TERBUKTI" || view.Track != "PPKPT" {
		t.Fatalf("hasil = %+v", view)
	}
	if view.MasterVersionID != "PM55_V1" {
		t.Errorf("master_version_id = %q, ingin PM55_V1", view.MasterVersionID)
	}
	if view.ReviewStatus != "PENDING_LEGAL_APPROVAL" {
		t.Errorf("review_status = %q", view.ReviewStatus)
	}
	if view.LegalBasis == nil || view.LegalBasis.Clause.Locator != "12" || view.LegalBasis.RegulationID != "PM55" {
		t.Errorf("dasar hukum = %+v", view.LegalBasis)
	}
	if len(view.ViolationIDs) != 1 || view.ViolationIDs[0] != "SEKSUAL" || len(view.Violations) != 1 || view.Violations[0].Label == "" {
		t.Errorf("unsur pelanggaran = %+v / %+v", view.ViolationIDs, view.Violations)
	}
	if view.Sanction == nil || view.Sanction.ID != "S006" || view.Sanction.Track != "PPKPT" {
		t.Errorf("sanksi = %+v", view.Sanction)
	}
	if len(view.Factors) != 1 || view.Factors[0].EvidenceNote != "BAI hal. 3" {
		t.Errorf("faktor = %+v", view.Factors)
	}
	if len(view.Followups) != 1 || len(view.FollowupIDs) != 1 || view.FollowupIDs[0] != "R04" {
		t.Errorf("followup = %+v", view.Followups)
	}
	if got := e.auditCount(reportID, audit.ActionAnalysisSaved); got != 1 {
		t.Errorf("audit ANALYSIS_SAVED = %d, ingin 1", got)
	}

	// Upsert: baris tetap satu, faktor & followup diganti utuh, dan kini
	// mendukung lebih dari satu unsur pelanggaran dan sanksi master per analisis.
	updated := validAnalysis(partyID)
	updated.ViolationIDs = []string{"SEKSUAL", "PSIKIS"}
	updated.SanctionID = ""
	updated.SanctionIDs = []string{"S002", "S003"}
	updated.Factors = nil
	updated.FollowupIDs = []string{"R04"}
	view, err = e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID, updated, "")
	if err != nil {
		t.Fatalf("SaveAnalysis upsert: %v", err)
	}
	if view.ID == 0 || view.Sanction == nil || view.Sanction.ID != "S002" {
		t.Errorf("upsert = %+v", view)
	}
	if len(view.Sanctions) != 2 || len(view.SanctionIDs) != 2 || view.SanctionIDs[0] != "S002" || view.SanctionIDs[1] != "S003" {
		t.Errorf("sanksi multi = %+v / %+v", view.Sanctions, view.SanctionIDs)
	}
	if len(view.ViolationIDs) != 2 || view.ViolationIDs[0] != "PSIKIS" || view.ViolationIDs[1] != "SEKSUAL" {
		t.Errorf("unsur multi = %+v", view.ViolationIDs)
	}
	if len(view.Violations) != 2 || view.Violations[0].Label == "" || view.Violations[1].Clause.Locator == "" {
		t.Errorf("detail unsur multi = %+v", view.Violations)
	}
	if view.LegalBasis == nil || view.LegalBasis.ViolationID != "PSIKIS" {
		t.Errorf("legal_basis kompatibilitas = %+v", view.LegalBasis)
	}
	if len(view.Factors) != 0 || len(view.FollowupIDs) != 1 || view.FollowupIDs[0] != "R04" {
		t.Errorf("relasi upsert = faktor %+v followup %+v", view.Factors, view.FollowupIDs)
	}
	var pivotCount int
	if err := e.pool.QueryRow(ctx,
		`SELECT count(*) FROM case_analysis_sanctions WHERE analysis_id = $1`,
		view.ID).Scan(&pivotCount); err != nil {
		t.Fatalf("hitung pivot sanksi: %v", err)
	}
	if pivotCount != 2 {
		t.Fatalf("pivot sanksi = %d, ingin 2", pivotCount)
	}
	var violationPivotCount int
	if err := e.pool.QueryRow(ctx,
		`SELECT count(*) FROM case_analysis_violations WHERE analysis_id = $1`,
		view.ID).Scan(&violationPivotCount); err != nil {
		t.Fatalf("hitung pivot unsur: %v", err)
	}
	if violationPivotCount != 2 {
		t.Fatalf("pivot unsur = %d, ingin 2", violationPivotCount)
	}
	// Legacy request sanction_id & violation_id tunggal tetap diterima.
	legacy := validAnalysis(partyID)
	legacy.ViolationIDs = nil
	legacy.ViolationID = "FISIK"
	legacy.SanctionID = "S001"
	legacyView, err := e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID, legacy, "")
	if err != nil {
		t.Fatalf("SaveAnalysis legacy sanction_id: %v", err)
	}
	if len(legacyView.SanctionIDs) != 1 || legacyView.SanctionIDs[0] != "S001" {
		t.Errorf("legacy sanksi = %+v", legacyView.SanctionIDs)
	}
	if len(legacyView.ViolationIDs) != 1 || legacyView.ViolationIDs[0] != "FISIK" {
		t.Errorf("legacy unsur = %+v", legacyView.ViolationIDs)
	}
	var count int
	if err := e.pool.QueryRow(ctx,
		`SELECT count(*) FROM case_analyses WHERE report_id = $1 AND party_id = $2`,
		reportID, partyID).Scan(&count); err != nil {
		t.Fatalf("hitung analisis: %v", err)
	}
	if count != 1 {
		t.Fatalf("case_analyses = %d, ingin 1", count)
	}
	if got := e.auditCount(reportID, audit.ActionAnalysisSaved); got != 3 {
		t.Errorf("audit ANALYSIS_SAVED = %d, ingin 3", got)
	}
}

// TestIntegrationSaveAnalysisCustomEntries memastikan faktor & sanksi teks
// bebas tersimpan per analisis, terbaca kembali, diganti utuh saat upsert,
// dan mengikuti aturan sanksi (tidak terbukti tanpa sanksi; sanksi custom
// dihitung sebagai sanksi terpilih pada jalur PPKPT).
func TestIntegrationSaveAnalysisCustomEntries(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	reportID, partyID := e.report("PEMERIKSAAN", e.satgasA)

	req := validAnalysis(partyID)
	req.CustomFactors = []analysis.CustomFactorRequest{
		{Kind: analysis.FactorMitigating, Label: "Korban dan pelaku telah berdamai", EvidenceNote: "Berita acara hal. 2"},
		{Kind: analysis.FactorAggravating, Label: "Pelaku mengulang perbuatan di unit lain", EvidenceNote: "Keterangan saksi"},
	}
	req.CustomSanctions = []analysis.CustomSanctionRequest{
		{Label: "Pencatatan etik di RISET", Severity: analysis.SeverityRingan},
		{Label: "Wajib pelatihan integritas 3 bulan"},
	}
	view, err := e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID, req, "")
	if err != nil {
		t.Fatalf("SaveAnalysis custom: %v", err)
	}
	if len(view.CustomFactors) != 2 || view.CustomFactors[0].Kind != "AGGRAVATING" || view.CustomFactors[1].Kind != "MITIGATING" {
		t.Errorf("faktor custom = %+v", view.CustomFactors)
	}
	if !view.CustomFactors[0].Custom || view.CustomFactors[0].EvidenceNote != "Keterangan saksi" || view.CustomFactors[0].Label == "" {
		t.Errorf("faktor custom pertama = %+v", view.CustomFactors[0])
	}
	if len(view.CustomSanctions) != 2 || view.CustomSanctions[0].Label != "Pencatatan etik di RISET" || view.CustomSanctions[0].Severity != "RINGAN" {
		t.Errorf("sanksi custom = %+v", view.CustomSanctions)
	}
	if !view.CustomSanctions[0].Custom || view.CustomSanctions[1].Severity != "" {
		t.Errorf("sanksi custom kedua = %+v", view.CustomSanctions[1])
	}
	// Daftar master tetap terpisah: sanksi/faktor custom tidak masuk pivot master.
	if len(view.SanctionIDs) != 1 || view.SanctionIDs[0] != "S006" || len(view.Factors) != 1 {
		t.Errorf("master ikut berubah = sanksi %+v faktor %+v", view.SanctionIDs, view.Factors)
	}

	// Upsert: entri custom diganti utuh, bukan ditambah.
	updated := validAnalysis(partyID)
	updated.CustomFactors = []analysis.CustomFactorRequest{
		{Kind: analysis.FactorMitigating, Label: "Faktor pengganti"},
	}
	updated.CustomSanctions = nil
	view, err = e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID, updated, "")
	if err != nil {
		t.Fatalf("SaveAnalysis upsert custom: %v", err)
	}
	if len(view.CustomFactors) != 1 || view.CustomFactors[0].Label != "Faktor pengganti" || len(view.CustomSanctions) != 0 {
		t.Errorf("custom setelah upsert = faktor %+v sanksi %+v", view.CustomFactors, view.CustomSanctions)
	}
	var factorCount, sanctionCount int
	if err := e.pool.QueryRow(ctx, `
		SELECT count(*) FROM case_analysis_factors_custom WHERE analysis_id = $1`,
		view.ID).Scan(&factorCount); err != nil {
		t.Fatalf("hitung faktor custom: %v", err)
	}
	if err := e.pool.QueryRow(ctx, `
		SELECT count(*) FROM case_analysis_sanctions_custom WHERE analysis_id = $1`,
		view.ID).Scan(&sanctionCount); err != nil {
		t.Fatalf("hitung sanksi custom: %v", err)
	}
	if factorCount != 1 || sanctionCount != 0 {
		t.Errorf("baris custom = faktor %d sanksi %d, ingin 1 dan 0", factorCount, sanctionCount)
	}

	// Terbukti PPKPT dengan sanksi custom saja tetap memenuhi minimal satu sanksi.
	customOnly := validAnalysis(partyID)
	customOnly.SanctionID = ""
	customOnly.CustomSanctions = []analysis.CustomSanctionRequest{{Label: "Sanksi tambahan tunggal"}}
	if _, err := e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID, customOnly, ""); err != nil {
		t.Fatalf("sanksi custom saja dianggap sanksi terpilih: %v", err)
	}

	// Tidak terbukti tidak boleh menampilkan sanksi custom.
	notProven := validAnalysis(partyID)
	notProven.Outcome = analysis.OutcomeTidakTerbukti
	notProven.SanctionID = ""
	notProven.FollowupIDs = []string{"R01"}
	notProven.CustomSanctions = []analysis.CustomSanctionRequest{{Label: "Sanksi terlarang"}}
	_, err = e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID, notProven, "")
	appErrStatus(t, err, 422)
}

func TestIntegrationAnalysesKelengkapanDanAkses(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	reportID, partyID := e.report("PEMERIKSAAN", e.satgasA)
	secondParty := e.addTerlapor(reportID)

	// Non-PJ ditolak 403 (baca maupun tulis).
	_, err := e.svc.SaveAnalysis(ctx, satgasActor(e.satgasB), reportID, validAnalysis(partyID), "")
	appErrStatus(t, err, http.StatusForbidden)
	_, err = e.svc.ListAnalyses(ctx, satgasActor(e.satgasB), reportID)
	appErrStatus(t, err, http.StatusForbidden)

	resp, err := e.svc.ListAnalyses(ctx, satgasActor(e.satgasA), reportID)
	if err != nil {
		t.Fatalf("ListAnalyses: %v", err)
	}
	if resp.TotalTerlapor != 2 || resp.AnalyzedCount != 0 || resp.Complete {
		t.Fatalf("status awal = %+v", resp)
	}
	if len(resp.Terlapor) != 2 || resp.Terlapor[0].Analyzed {
		t.Fatalf("terlapor awal = %+v", resp.Terlapor)
	}

	if _, err := e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID, validAnalysis(partyID), ""); err != nil {
		t.Fatalf("SaveAnalysis pertama: %v", err)
	}
	resp, err = e.svc.ListAnalyses(ctx, satgasActor(e.satgasA), reportID)
	if err != nil {
		t.Fatalf("ListAnalyses: %v", err)
	}
	if resp.AnalyzedCount != 1 || resp.Complete || len(resp.Analyses) != 1 {
		t.Fatalf("status setengah = %+v", resp)
	}

	if _, err := e.svc.SaveAnalysis(ctx, satgasActor(e.satgasA), reportID, validAnalysis(secondParty), ""); err != nil {
		t.Fatalf("SaveAnalysis kedua: %v", err)
	}
	resp, err = e.svc.ListAnalyses(ctx, satgasActor(e.satgasA), reportID)
	if err != nil {
		t.Fatalf("ListAnalyses: %v", err)
	}
	if resp.AnalyzedCount != 2 || !resp.Complete || len(resp.Analyses) != 2 {
		t.Fatalf("status lengkap = %+v", resp)
	}
}

func TestIntegrationAnalysisKunciStatusDanValidasi(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	actor := satgasActor(e.satgasA)

	// Di luar PEMERIKSAAN ditolak 409.
	lockedID, lockedParty := e.report("REKOMENDASI", e.satgasA)
	_, err := e.svc.SaveAnalysis(ctx, actor, lockedID, validAnalysis(lockedParty), "")
	appErrStatus(t, err, http.StatusConflict)

	reportID, partyID := e.report("PEMERIKSAAN", e.satgasA)

	// Pihak bukan milik kasus -> 404 anti-IDOR.
	otherID, otherParty := e.report("PEMERIKSAAN", e.satgasA)
	req := validAnalysis(otherParty)
	req.PartyID = otherParty
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusNotFound)
	_ = otherID
	// Pihak KORBAN bukan terlapor -> 422.
	var korbanID int64
	if err := e.pool.QueryRow(ctx, `
		SELECT id FROM parties WHERE report_id = $1 AND party_type = 'KORBAN'`, reportID,
	).Scan(&korbanID); err != nil {
		t.Fatalf("baca korban: %v", err)
	}
	req = validAnalysis(korbanID)
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusUnprocessableEntity)

	// TIDAK_TERBUKTI tidak boleh menampilkan sanksi PPKPT.
	req = validAnalysis(partyID)
	req.Outcome = analysis.OutcomeTidakTerbukti
	req.FollowupIDs = []string{"R01"}
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusUnprocessableEntity)

	// TIDAK_TERBUKTI tanpa sanksi + followup R01 valid.
	req.SanctionID = ""
	if _, err := e.svc.SaveAnalysis(ctx, actor, reportID, req, ""); err != nil {
		t.Fatalf("SaveAnalysis tidak terbukti: %v", err)
	}

	// TERBUKTI PPKPT wajib sanksi dengan actor_role yang cocok.
	req = validAnalysis(partyID)
	req.SanctionID = ""
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusUnprocessableEntity)
	req.SanctionID = "S023" // sanksi Kode Etik, bukan PPKPT
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusUnprocessableEntity)

	// Satgas boleh memilih sanksi dari kelompok actor_role lain (soft warning
	// di FE); backend tidak lagi menolak mismatch parties.category.
	req.SanctionID = "S007" // sanksi DOSEN_NON_ASN dipilih untuk terlapor MAHASISWA
	roleMismatchView, err := e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	if err != nil {
		t.Fatalf("SaveAnalysis sanksi role lain seharusnya diterima: %v", err)
	}
	if roleMismatchView.Sanction == nil || roleMismatchView.Sanction.ID != "S007" || roleMismatchView.Sanction.ActorRole != "DOSEN_NON_ASN" {
		t.Fatalf("sanksi role lain = %+v", roleMismatchView.Sanction)
	}

	// Followup tidak cocok outcome ditolak.
	req = validAnalysis(partyID)
	req.FollowupIDs = []string{"R01"}
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusUnprocessableEntity)

	// Revisi R24: followup tingkat kasus (R05–R08) ditolak di analisis per terlapor.
	req = validAnalysis(partyID)
	req.FollowupIDs = []string{"R05"}
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusUnprocessableEntity)
	req.FollowupIDs = []string{"R04", "R06"}
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusUnprocessableEntity)

	// Revisi R25: unsur pelanggaran tidak dikenal ditolak.
	req = validAnalysis(partyID)
	req.ViolationIDs = []string{"TIDAK_ADA"}
	_, err = e.svc.SaveAnalysis(ctx, actor, reportID, req, "")
	appErrStatus(t, err, http.StatusUnprocessableEntity)

	// Faktor cukup dipilih (checkmark); catatan bukti tidak lagi wajib.
	req = validAnalysis(partyID)
	req.Factors = []analysis.FactorRequest{{FactorID: "AGGRAVATING_03"}}
	if _, err := e.svc.SaveAnalysis(ctx, actor, reportID, req, ""); err != nil {
		t.Fatalf("SaveAnalysis faktor tanpa bukti seharusnya diterima: %v", err)
	}

	// Jalur KODE_ETIK terpisah, memakai sanksi KODE_ETIK, dan mendukung
	// lebih dari satu unsur pelanggaran Kode Etik (R25).
	ethics := analysis.AnalysisRequest{
		PartyID:            partyID,
		Outcome:            analysis.OutcomeTerbukti,
		Track:              analysis.TrackKodeEtik,
		EthicsViolationIDs: []string{"E01", "E03"},
		SanctionID:         "S023",
		DeliberationNote:   "Jalur etik terpisah.",
		FollowupIDs:        []string{"R04"},
	}
	view, err := e.svc.SaveAnalysis(ctx, actor, reportID, ethics, "")
	if err != nil {
		t.Fatalf("SaveAnalysis KODE_ETIK: %v", err)
	}
	if view.Track != "KODE_ETIK" || view.MasterVersionID != "TELU_ETIK_MHS_V1" {
		t.Errorf("analisis etik = %+v", view)
	}
	if len(view.EthicsViolationIDs) != 2 || view.EthicsViolationIDs[0] != "E01" || view.EthicsViolationIDs[1] != "E03" {
		t.Errorf("unsur etik = %+v", view.EthicsViolationIDs)
	}
	if len(view.EthicsViolations) != 2 || view.EthicsViolations[0].Label == "" || view.EthicsViolations[1].Clause.Locator == "" {
		t.Errorf("detail unsur etik = %+v", view.EthicsViolations)
	}
	if view.LegalBasis == nil || view.LegalBasis.EthicsViolationID != "E01" || view.LegalBasis.RegulationID != "TELU_ETIK_MHS" {
		t.Errorf("dasar hukum etik = %+v", view.LegalBasis)
	}
}
