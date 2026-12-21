package analysis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/master"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/db"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/jackc/pgx/v5"
)

// ClauseView adalah pasal master.
type ClauseView struct {
	ID      string `json:"id"`
	Locator string `json:"locator"`
	Summary string `json:"summary"`
	Kind    string `json:"kind"`
}

// LegalBasisView adalah dasar hukum turunan dari unsur -> pasal -> regulasi.
type LegalBasisView struct {
	ViolationID          string     `json:"violation_id,omitempty"`
	ViolationLabel       string     `json:"violation_label,omitempty"`
	EthicsViolationID    string     `json:"ethics_violation_id,omitempty"`
	EthicsViolationLabel string     `json:"ethics_violation_label,omitempty"`
	Clause               ClauseView `json:"clause"`
	RegulationID         string     `json:"regulation_id"`
	RegulationNumber     string     `json:"regulation_number"`
	RegulationTitle      string     `json:"regulation_title"`
	VersionID            string     `json:"version_id"`
	ReviewStatus         string     `json:"review_status"`
}

// ViolationBasisView adalah satu unsur pelanggaran terpilih beserta dasar
// hukumnya. Sejak R25 satu analisis dapat memuat lebih dari satu unsur.
type ViolationBasisView struct {
	ID               string     `json:"id"`
	Label            string     `json:"label"`
	Clause           ClauseView `json:"clause"`
	RegulationID     string     `json:"regulation_id"`
	RegulationNumber string     `json:"regulation_number"`
	RegulationTitle  string     `json:"regulation_title"`
	VersionID        string     `json:"version_id"`
	ReviewStatus     string     `json:"review_status"`
}

// FactorView adalah faktor terpilih beserta bukti dan pasalnya.
type FactorView struct {
	ID               string     `json:"id"`
	Kind             string     `json:"kind"`
	Label            string     `json:"label"`
	EvidenceRequired bool       `json:"evidence_required"`
	EvidenceNote     string     `json:"evidence_note"`
	Clause           ClauseView `json:"clause"`
}

// SanctionView adalah alternatif sanksi terpilih pada analisis.
type SanctionView struct {
	ID        string     `json:"id"`
	ActorRole string     `json:"actor_role"`
	Level     string     `json:"level"`
	Label     string     `json:"label"`
	Authority string     `json:"authority"`
	Track     string     `json:"track"`
	Clause    ClauseView `json:"clause"`
}

// CustomFactorView adalah faktor meringankan/memberatkan teks bebas di luar
// master regulasi. Kind mengikuti master: MITIGATING atau AGGRAVATING.
type CustomFactorView struct {
	ID           int64  `json:"id"`
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	EvidenceNote string `json:"evidence_note"`
	Custom       bool   `json:"custom"`
}

// CustomSanctionView adalah sanksi teks bebas di luar master regulasi.
// Severity opsional (RINGAN/SEDANG/BERAT).
type CustomSanctionView struct {
	ID       int64  `json:"id"`
	Label    string `json:"label"`
	Severity string `json:"severity,omitempty"`
	Custom   bool   `json:"custom"`
}

// FollowupView adalah rekomendasi Satgas terpilih pada analisis.
type FollowupView struct {
	ID      string     `json:"id"`
	Outcome string     `json:"outcome"`
	Label   string     `json:"label"`
	Clause  ClauseView `json:"clause"`
}

// AnalysisView adalah hasil analisis satu terlapor.
type AnalysisView struct {
	ID                   int64                `json:"id"`
	PartyID              int64                `json:"party_id"`
	PartyName            string               `json:"party_name"`
	PartyCategory        string               `json:"party_category"`
	Outcome              string               `json:"outcome"`
	Track                string               `json:"track"`
	ViolationID          string               `json:"violation_id,omitempty"`
	ViolationLabel       string               `json:"violation_label,omitempty"`
	ViolationIDs         []string             `json:"violation_ids"`
	Violations           []ViolationBasisView `json:"violations"`
	EthicsViolationID    string               `json:"ethics_violation_id,omitempty"`
	EthicsViolationLabel string               `json:"ethics_violation_label,omitempty"`
	EthicsViolationIDs   []string             `json:"ethics_violation_ids"`
	EthicsViolations     []ViolationBasisView `json:"ethics_violations"`
	SanctionID           string               `json:"sanction_id,omitempty"`
	Sanction             *SanctionView   `json:"sanction,omitempty"`
	SanctionIDs          []string        `json:"sanction_ids"`
	Sanctions            []SanctionView  `json:"sanctions"`
	DeliberationNote     string          `json:"deliberation_note"`
	MasterVersionID      string          `json:"master_version_id"`
	ReviewStatus         string          `json:"review_status"`
	LegalBasis           *LegalBasisView `json:"legal_basis,omitempty"`
	Factors              []FactorView         `json:"factors"`
	CustomFactors        []CustomFactorView   `json:"custom_factors"`
	CustomSanctions      []CustomSanctionView `json:"custom_sanctions"`
	Followups            []FollowupView       `json:"followups"`
	FollowupIDs          []string        `json:"followup_ids"`
	CreatedBy            MemberRef       `json:"created_by"`
	CreatedAt            time.Time       `json:"created_at"`
	UpdatedAt            time.Time       `json:"updated_at"`
}

// TerlaporStatus adalah status kelengkapan analisis satu pihak TERLAPOR.
type TerlaporStatus struct {
	PartyID  int64  `json:"party_id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Analyzed bool   `json:"analyzed"`
}

// AnalysesResponse adalah respons GET /api/cases/{id}/analyses. Items adalah
// alias Analyses agar konsisten dengan pola daftar endpoint lain.
type AnalysesResponse struct {
	Analyses      []AnalysisView   `json:"analyses"`
	Items         []AnalysisView   `json:"items"`
	Terlapor      []TerlaporStatus `json:"terlapor"`
	AnalyzedCount int              `json:"analyzed_count"`
	TotalTerlapor int              `json:"total_terlapor"`
	Complete      bool             `json:"complete"`
}

type analysisRow struct {
	id              int64
	partyID         int64
	partyName       string
	partyCategory   string
	outcome         string
	track           string
	violationID     string
	violationLabel  string
	ethicsID        string
	ethicsLabel     string
	sanctionID      string
	sanctionLabel   string
	sanctionLevel   string
	sanctionRole    string
	sanctionAuth    string
	sanctionTrack   string
	sanctionClause  ClauseView
	deliberation    string
	masterVersionID string
	reviewStatus    string
	createdByID     int64
	createdByName   string
	createdAt       time.Time
	updatedAt       time.Time
	violationClause ClauseView
	violationRegID  string
	violationRegNo  string
	violationRegTtl string
	violationVerID  string
	violationStatus string
	ethicsClause    ClauseView
	ethicsRegID     string
	ethicsRegNo     string
	ethicsRegTtl    string
	ethicsVerID     string
	ethicsStatus    string
}

const analysesBaseSQL = `
SELECT ca.id, ca.party_id, COALESCE(p.name, ''), COALESCE(p.category, ''),
       ca.outcome, ca.track,
       COALESCE(ca.violation_id, ''), COALESCE(v.label, ''),
       COALESCE(ca.ethics_violation_id, ''), COALESCE(evo.label, ''),
       COALESCE(ca.sanction_id, ''), COALESCE(s.label, ''), COALESCE(s.level, ''),
       COALESCE(s.actor_role, ''), COALESCE(s.authority, ''), COALESCE(s.track, ''),
       COALESCE(scl.id, ''), COALESCE(scl.locator, ''), COALESCE(scl.summary, ''), COALESCE(scl.kind, ''),
       COALESCE(ca.deliberation_note, ''), COALESCE(ca.master_version_id, ''),
       COALESCE(mv.review_status, ''),
       ca.created_by, u.name, ca.created_at, ca.updated_at,
       COALESCE(vc.id, ''), COALESCE(vc.locator, ''), COALESCE(vc.summary, ''), COALESCE(vc.kind, ''),
       COALESCE(vr.id, ''), COALESCE(vr.number, ''), COALESCE(vr.title, ''),
       COALESCE(vv.id, ''), COALESCE(vv.review_status, ''),
       COALESCE(ec.id, ''), COALESCE(ec.locator, ''), COALESCE(ec.summary, ''), COALESCE(ec.kind, ''),
       COALESCE(er.id, ''), COALESCE(er.number, ''), COALESCE(er.title, ''),
       COALESCE(evv.id, ''), COALESCE(evv.review_status, '')
FROM case_analyses ca
JOIN parties p ON p.id = ca.party_id
JOIN users u ON u.id = ca.created_by
LEFT JOIN ppkpt_master.violations v ON v.id = ca.violation_id
LEFT JOIN ppkpt_master.ethics_violations evo ON evo.id = ca.ethics_violation_id
LEFT JOIN ppkpt_master.sanctions s ON s.id = ca.sanction_id
LEFT JOIN ppkpt_master.clauses scl ON scl.id = s.clause_id
LEFT JOIN ppkpt_master.versions mv ON mv.id = ca.master_version_id
LEFT JOIN ppkpt_master.clauses vc ON vc.id = v.clause_id
LEFT JOIN ppkpt_master.versions vv ON vv.id = vc.version_id
LEFT JOIN ppkpt_master.regulations vr ON vr.id = vv.regulation_id
LEFT JOIN ppkpt_master.clauses ec ON ec.id = evo.clause_id
LEFT JOIN ppkpt_master.versions evv ON evv.id = ec.version_id
LEFT JOIN ppkpt_master.regulations er ON er.id = evv.regulation_id`

const analysesByReportSQL = analysesBaseSQL + `
WHERE ca.report_id = $1
ORDER BY ca.party_id, ca.id`

const analysisByIDSQL = analysesBaseSQL + `
WHERE ca.id = $1 AND ca.report_id = $2`

const analysisViolationsSQL = `
SELECT v.id, COALESCE(v.label, ''),
       COALESCE(c.id, ''), COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, ''),
       COALESCE(r.id, ''), COALESCE(r.number, ''), COALESCE(r.title, ''),
       COALESCE(ver.id, ''), COALESCE(ver.review_status, '')
FROM case_analysis_violations av
JOIN ppkpt_master.violations v ON v.id = av.violation_id
JOIN ppkpt_master.clauses c ON c.id = v.clause_id
JOIN ppkpt_master.versions ver ON ver.id = c.version_id
JOIN ppkpt_master.regulations r ON r.id = ver.regulation_id
WHERE av.analysis_id = $1
ORDER BY v.id`

const analysisEthicsViolationsSQL = `
SELECT e.id, COALESCE(e.label, ''),
       COALESCE(c.id, ''), COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, ''),
       COALESCE(r.id, ''), COALESCE(r.number, ''), COALESCE(r.title, ''),
       COALESCE(ver.id, ''), COALESCE(ver.review_status, '')
FROM case_analysis_ethics_violations aev
JOIN ppkpt_master.ethics_violations e ON e.id = aev.ethics_violation_id
JOIN ppkpt_master.clauses c ON c.id = e.clause_id
JOIN ppkpt_master.versions ver ON ver.id = c.version_id
JOIN ppkpt_master.regulations r ON r.id = ver.regulation_id
WHERE aev.analysis_id = $1
ORDER BY e.id`

const analysisFactorsSQL = `
SELECT f.id, COALESCE(f.kind, ''), COALESCE(f.label, ''), COALESCE(f.evidence_required, FALSE),
       COALESCE(c.id, ''), COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, ''),
       COALESCE(af.evidence_note, '')
FROM case_analysis_factors af
JOIN ppkpt_master.factors f ON f.id = af.factor_id
JOIN ppkpt_master.clauses c ON c.id = f.clause_id
WHERE af.analysis_id = $1
ORDER BY f.kind, f.id`

const analysisFollowupsSQL = `
SELECT f.id, COALESCE(f.outcome, ''), COALESCE(f.label, ''),
       COALESCE(c.id, ''), COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, '')
FROM case_analysis_followups af
JOIN ppkpt_master.followups f ON f.id = af.followup_id
JOIN ppkpt_master.clauses c ON c.id = f.clause_id
WHERE af.analysis_id = $1
ORDER BY f.id`

const analysisSanctionsSQL = `
SELECT s.id, COALESCE(s.actor_role, ''), COALESCE(s.level, ''), COALESCE(s.label, ''),
       COALESCE(s.authority, ''), COALESCE(s.track, ''),
       COALESCE(c.id, ''), COALESCE(c.locator, ''), COALESCE(c.summary, ''), COALESCE(c.kind, '')
FROM case_analysis_sanctions cas
JOIN ppkpt_master.sanctions s ON s.id = cas.sanction_id
JOIN ppkpt_master.clauses c ON c.id = s.clause_id
WHERE cas.analysis_id = $1
ORDER BY s.id`

const analysisCustomFactorsSQL = `
SELECT id, kind, label, COALESCE(evidence_note, '')
FROM case_analysis_factors_custom
WHERE analysis_id = $1
ORDER BY kind, id`

const analysisCustomSanctionsSQL = `
SELECT id, label, COALESCE(severity, '')
FROM case_analysis_sanctions_custom
WHERE analysis_id = $1
ORDER BY id`

func scanAnalysisRow(row pgx.Row) (analysisRow, error) {
	var r analysisRow
	err := row.Scan(
		&r.id, &r.partyID, &r.partyName, &r.partyCategory,
		&r.outcome, &r.track,
		&r.violationID, &r.violationLabel,
		&r.ethicsID, &r.ethicsLabel,
		&r.sanctionID, &r.sanctionLabel, &r.sanctionLevel,
		&r.sanctionRole, &r.sanctionAuth, &r.sanctionTrack,
		&r.sanctionClause.ID, &r.sanctionClause.Locator, &r.sanctionClause.Summary, &r.sanctionClause.Kind,
		&r.deliberation, &r.masterVersionID, &r.reviewStatus,
		&r.createdByID, &r.createdByName, &r.createdAt, &r.updatedAt,
		&r.violationClause.ID, &r.violationClause.Locator, &r.violationClause.Summary, &r.violationClause.Kind,
		&r.violationRegID, &r.violationRegNo, &r.violationRegTtl,
		&r.violationVerID, &r.violationStatus,
		&r.ethicsClause.ID, &r.ethicsClause.Locator, &r.ethicsClause.Summary, &r.ethicsClause.Kind,
		&r.ethicsRegID, &r.ethicsRegNo, &r.ethicsRegTtl,
		&r.ethicsVerID, &r.ethicsStatus,
	)
	return r, err
}

func (r analysisRow) baseView() AnalysisView {
	view := AnalysisView{
		ID:                   r.id,
		PartyID:              r.partyID,
		PartyName:            r.partyName,
		PartyCategory:        r.partyCategory,
		Outcome:              r.outcome,
		Track:                r.track,
		ViolationID:          r.violationID,
		ViolationLabel:       r.violationLabel,
		ViolationIDs:         []string{},
		Violations:           []ViolationBasisView{},
		EthicsViolationID:    r.ethicsID,
		EthicsViolationLabel: r.ethicsLabel,
		EthicsViolationIDs:   []string{},
		EthicsViolations:     []ViolationBasisView{},
		SanctionID:           r.sanctionID,
		SanctionIDs:          []string{},
		Sanctions:            []SanctionView{},
		DeliberationNote:     r.deliberation,
		MasterVersionID:      r.masterVersionID,
		ReviewStatus:         r.reviewStatus,
		Factors:              []FactorView{},
		CustomFactors:        []CustomFactorView{},
		CustomSanctions:      []CustomSanctionView{},
		Followups:            []FollowupView{},
		FollowupIDs:          []string{},
		CreatedBy:            MemberRef{ID: r.createdByID, Name: r.createdByName},
		CreatedAt:            r.createdAt,
		UpdatedAt:            r.updatedAt,
	}
	if r.violationID != "" {
		view.LegalBasis = &LegalBasisView{
			ViolationID:      r.violationID,
			ViolationLabel:   r.violationLabel,
			Clause:           r.violationClause,
			RegulationID:     r.violationRegID,
			RegulationNumber: r.violationRegNo,
			RegulationTitle:  r.violationRegTtl,
			VersionID:        r.violationVerID,
			ReviewStatus:     r.violationStatus,
		}
	} else if r.ethicsID != "" {
		view.LegalBasis = &LegalBasisView{
			EthicsViolationID:    r.ethicsID,
			EthicsViolationLabel: r.ethicsLabel,
			Clause:               r.ethicsClause,
			RegulationID:         r.ethicsRegID,
			RegulationNumber:     r.ethicsRegNo,
			RegulationTitle:      r.ethicsRegTtl,
			VersionID:            r.ethicsVerID,
			ReviewStatus:         r.ethicsStatus,
		}
	}
	if view.ReviewStatus == "" && view.LegalBasis != nil {
		view.ReviewStatus = view.LegalBasis.ReviewStatus
	}
	if r.sanctionID != "" {
		primary := SanctionView{
			ID:        r.sanctionID,
			ActorRole: r.sanctionRole,
			Level:     r.sanctionLevel,
			Label:     r.sanctionLabel,
			Authority: r.sanctionAuth,
			Track:     r.sanctionTrack,
			Clause:    r.sanctionClause,
		}
		view.Sanction = &primary
		view.Sanctions = append(view.Sanctions, primary)
		view.SanctionIDs = append(view.SanctionIDs, r.sanctionID)
	}
	return view
}

// LoadViews membaca seluruh analisis satu kasus beserta faktor dan tindak
// lanjutnya dari master. Diekspor agar modul kasus dan keputusan dapat memakai
// proyeksi yang sama.
func LoadViews(ctx context.Context, q db.DBTX, reportID int64) ([]AnalysisView, error) {
	rows, err := q.Query(ctx, analysesByReportSQL, reportID)
	if err != nil {
		return nil, fmt.Errorf("analysis: baca analisis: %w", err)
	}
	rowList := make([]analysisRow, 0, 4)
	for rows.Next() {
		r, err := scanAnalysisRow(rows)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("analysis: baca analisis: %w", err)
		}
		rowList = append(rowList, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("analysis: iterasi analisis: %w", err)
	}
	rows.Close()

	items := make([]AnalysisView, 0, len(rowList))
	for _, r := range rowList {
		view, err := loadAnalysisDetails(ctx, q, r)
		if err != nil {
			return nil, err
		}
		items = append(items, view)
	}
	return items, nil
}

func loadAnalysisByID(ctx context.Context, q db.DBTX, reportID, analysisID int64) (AnalysisView, error) {
	r, err := scanAnalysisRow(q.QueryRow(ctx, analysisByIDSQL, analysisID, reportID))
	if errors.Is(err, pgx.ErrNoRows) {
		return AnalysisView{}, httpx.ErrNotFound()
	}
	if err != nil {
		return AnalysisView{}, fmt.Errorf("analysis: baca analisis: %w", err)
	}
	return loadAnalysisDetails(ctx, q, r)
}

func loadViolationBases(ctx context.Context, q db.DBTX, query string, analysisID int64) ([]ViolationBasisView, error) {
	rows, err := q.Query(ctx, query, analysisID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ViolationBasisView, 0, 4)
	for rows.Next() {
		var item ViolationBasisView
		if err := rows.Scan(
			&item.ID, &item.Label,
			&item.Clause.ID, &item.Clause.Locator, &item.Clause.Summary, &item.Clause.Kind,
			&item.RegulationID, &item.RegulationNumber, &item.RegulationTitle,
			&item.VersionID, &item.ReviewStatus,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func loadAnalysisDetails(ctx context.Context, q db.DBTX, r analysisRow) (AnalysisView, error) {
	view := r.baseView()

	violations, err := loadViolationBases(ctx, q, analysisViolationsSQL, r.id)
	if err != nil {
		return AnalysisView{}, fmt.Errorf("analysis: baca unsur pelanggaran: %w", err)
	}
	view.Violations = violations
	view.ViolationIDs = make([]string, 0, len(violations))
	for _, violation := range violations {
		view.ViolationIDs = append(view.ViolationIDs, violation.ID)
	}
	if len(violations) > 0 {
		first := violations[0]
		view.ViolationID = first.ID
		view.ViolationLabel = first.Label
		view.LegalBasis = &LegalBasisView{
			ViolationID:      first.ID,
			ViolationLabel:   first.Label,
			Clause:           first.Clause,
			RegulationID:     first.RegulationID,
			RegulationNumber: first.RegulationNumber,
			RegulationTitle:  first.RegulationTitle,
			VersionID:        first.VersionID,
			ReviewStatus:     first.ReviewStatus,
		}
	}

	ethicsViolations, err := loadViolationBases(ctx, q, analysisEthicsViolationsSQL, r.id)
	if err != nil {
		return AnalysisView{}, fmt.Errorf("analysis: baca unsur pelanggaran kode etik: %w", err)
	}
	view.EthicsViolations = ethicsViolations
	view.EthicsViolationIDs = make([]string, 0, len(ethicsViolations))
	for _, violation := range ethicsViolations {
		view.EthicsViolationIDs = append(view.EthicsViolationIDs, violation.ID)
	}
	if len(ethicsViolations) > 0 {
		first := ethicsViolations[0]
		view.EthicsViolationID = first.ID
		view.EthicsViolationLabel = first.Label
		view.LegalBasis = &LegalBasisView{
			EthicsViolationID:    first.ID,
			EthicsViolationLabel: first.Label,
			Clause:               first.Clause,
			RegulationID:         first.RegulationID,
			RegulationNumber:     first.RegulationNumber,
			RegulationTitle:      first.RegulationTitle,
			VersionID:            first.VersionID,
			ReviewStatus:         first.ReviewStatus,
		}
	}
	if view.ReviewStatus == "" && view.LegalBasis != nil {
		view.ReviewStatus = view.LegalBasis.ReviewStatus
	}

	factorRows, err := q.Query(ctx, analysisFactorsSQL, r.id)
	if err != nil {
		return AnalysisView{}, fmt.Errorf("analysis: baca faktor: %w", err)
	}
	for factorRows.Next() {
		var factor FactorView
		if err := factorRows.Scan(
			&factor.ID, &factor.Kind, &factor.Label, &factor.EvidenceRequired,
			&factor.Clause.ID, &factor.Clause.Locator, &factor.Clause.Summary, &factor.Clause.Kind,
			&factor.EvidenceNote,
		); err != nil {
			factorRows.Close()
			return AnalysisView{}, fmt.Errorf("analysis: baca faktor: %w", err)
		}
		view.Factors = append(view.Factors, factor)
	}
	if err := factorRows.Err(); err != nil {
		factorRows.Close()
		return AnalysisView{}, fmt.Errorf("analysis: iterasi faktor: %w", err)
	}
	factorRows.Close()

	customFactorRows, err := q.Query(ctx, analysisCustomFactorsSQL, r.id)
	if err != nil {
		return AnalysisView{}, fmt.Errorf("analysis: baca faktor tambahan: %w", err)
	}
	for customFactorRows.Next() {
		factor := CustomFactorView{Custom: true}
		if err := customFactorRows.Scan(&factor.ID, &factor.Kind, &factor.Label, &factor.EvidenceNote); err != nil {
			customFactorRows.Close()
			return AnalysisView{}, fmt.Errorf("analysis: baca faktor tambahan: %w", err)
		}
		view.CustomFactors = append(view.CustomFactors, factor)
	}
	if err := customFactorRows.Err(); err != nil {
		customFactorRows.Close()
		return AnalysisView{}, fmt.Errorf("analysis: iterasi faktor tambahan: %w", err)
	}
	customFactorRows.Close()

	followupRows, err := q.Query(ctx, analysisFollowupsSQL, r.id)
	if err != nil {
		return AnalysisView{}, fmt.Errorf("analysis: baca tindak lanjut: %w", err)
	}
	for followupRows.Next() {
		var followup FollowupView
		if err := followupRows.Scan(
			&followup.ID, &followup.Outcome, &followup.Label,
			&followup.Clause.ID, &followup.Clause.Locator, &followup.Clause.Summary, &followup.Clause.Kind,
		); err != nil {
			followupRows.Close()
			return AnalysisView{}, fmt.Errorf("analysis: baca tindak lanjut: %w", err)
		}
		view.Followups = append(view.Followups, followup)
		view.FollowupIDs = append(view.FollowupIDs, followup.ID)
	}
	if err := followupRows.Err(); err != nil {
		followupRows.Close()
		return AnalysisView{}, fmt.Errorf("analysis: iterasi tindak lanjut: %w", err)
	}
	followupRows.Close()

	sanctionRows, err := q.Query(ctx, analysisSanctionsSQL, r.id)
	if err != nil {
		return AnalysisView{}, fmt.Errorf("analysis: baca sanksi: %w", err)
	}
	sanctions := make([]SanctionView, 0, 4)
	for sanctionRows.Next() {
		var sanction SanctionView
		if err := sanctionRows.Scan(
			&sanction.ID, &sanction.ActorRole, &sanction.Level, &sanction.Label,
			&sanction.Authority, &sanction.Track,
			&sanction.Clause.ID, &sanction.Clause.Locator, &sanction.Clause.Summary, &sanction.Clause.Kind,
		); err != nil {
			sanctionRows.Close()
			return AnalysisView{}, fmt.Errorf("analysis: baca sanksi: %w", err)
		}
		sanctions = append(sanctions, sanction)
	}
	if err := sanctionRows.Err(); err != nil {
		sanctionRows.Close()
		return AnalysisView{}, fmt.Errorf("analysis: iterasi sanksi: %w", err)
	}
	sanctionRows.Close()
	if len(sanctions) > 0 {
		view.Sanctions = sanctions
		view.SanctionIDs = make([]string, 0, len(sanctions))
		for _, sanction := range sanctions {
			view.SanctionIDs = append(view.SanctionIDs, sanction.ID)
		}
		primary := sanctions[0]
		view.Sanction = &primary
		view.SanctionID = primary.ID
	}

	customSanctionRows, err := q.Query(ctx, analysisCustomSanctionsSQL, r.id)
	if err != nil {
		return AnalysisView{}, fmt.Errorf("analysis: baca sanksi tambahan: %w", err)
	}
	for customSanctionRows.Next() {
		sanction := CustomSanctionView{Custom: true}
		if err := customSanctionRows.Scan(&sanction.ID, &sanction.Label, &sanction.Severity); err != nil {
			customSanctionRows.Close()
			return AnalysisView{}, fmt.Errorf("analysis: baca sanksi tambahan: %w", err)
		}
		view.CustomSanctions = append(view.CustomSanctions, sanction)
	}
	if err := customSanctionRows.Err(); err != nil {
		customSanctionRows.Close()
		return AnalysisView{}, fmt.Errorf("analysis: iterasi sanksi tambahan: %w", err)
	}
	customSanctionRows.Close()
	return view, nil
}

// SaveAnalysis membuat atau memperbarui analisis satu terlapor (upsert).
func (s *Service) SaveAnalysis(
	ctx context.Context,
	actor Actor,
	reportID int64,
	req AnalysisRequest,
	ip string,
) (AnalysisView, error) {
	if actor.Role != auth.RoleSatgas {
		return AnalysisView{}, httpx.ErrForbidden()
	}
	input, appErr := req.Validate()
	if appErr != nil {
		return AnalysisView{}, appErr
	}

	var view AnalysisView
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := s.requireWritableCase(ctx, tx, reportID, actor.UserID); err != nil {
			return err
		}

		var partyType string
		err := tx.QueryRow(ctx, `
			SELECT party_type
			FROM parties
			WHERE report_id = $1 AND id = $2`,
			reportID, input.PartyID,
		).Scan(&partyType)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.ErrNotFound()
		}
		if err != nil {
			return fmt.Errorf("analysis: baca pihak: %w", err)
		}
		if partyType != "TERLAPOR" {
			return fieldValidation("party_id", "Pihak yang dianalisis harus berjenis TERLAPOR.")
		}

		derivedVersion, err := validateTrackMaster(ctx, tx, input)
		if err != nil {
			return err
		}
		masterVersionID := input.MasterVersionID
		if masterVersionID == "" {
			masterVersionID = derivedVersion
		} else if masterVersionID != derivedVersion {
			return fieldValidation("master_version_id", "Versi master tidak sesuai dengan unsur yang dipilih.")
		}

		if err := validateSanction(ctx, tx, input); err != nil {
			return err
		}
		if err := validateFactors(ctx, tx, input.Factors); err != nil {
			return err
		}
		if err := validateFollowups(ctx, tx, input.Outcome, input.FollowupIDs); err != nil {
			return err
		}

		primarySanctionID := ""
		if len(input.SanctionIDs) > 0 {
			primarySanctionID = input.SanctionIDs[0]
		}
		// Kolom tunggal lama diisi unsur pertama untuk kompatibilitas; daftar
		// lengkap disimpan di pivot case_analysis_(ethics_)violations (R25).
		primaryViolationID := ""
		if len(input.ViolationIDs) > 0 {
			primaryViolationID = input.ViolationIDs[0]
		}
		primaryEthicsID := ""
		if len(input.EthicsViolationIDs) > 0 {
			primaryEthicsID = input.EthicsViolationIDs[0]
		}

		var analysisID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO case_analyses
				(report_id, party_id, outcome, track, violation_id, ethics_violation_id,
				 sanction_id, deliberation_note, master_version_id, created_by)
			VALUES ($1, $2, $3, $4, NULLIF($5, ''), NULLIF($6, ''), NULLIF($7, ''), $8, $9, $10)
			ON CONFLICT (report_id, party_id) DO UPDATE SET
				outcome = EXCLUDED.outcome,
				track = EXCLUDED.track,
				violation_id = EXCLUDED.violation_id,
				ethics_violation_id = EXCLUDED.ethics_violation_id,
				sanction_id = EXCLUDED.sanction_id,
				deliberation_note = EXCLUDED.deliberation_note,
				master_version_id = EXCLUDED.master_version_id,
				updated_at = now()
			RETURNING id`,
			reportID, input.PartyID, input.Outcome, input.Track,
			primaryViolationID, primaryEthicsID, primarySanctionID,
			nullIfEmpty(input.DeliberationNote), masterVersionID, actor.UserID,
		).Scan(&analysisID); err != nil {
			return fmt.Errorf("analysis: simpan analisis: %w", err)
		}

		if _, err := tx.Exec(ctx,
			`DELETE FROM case_analysis_violations WHERE analysis_id = $1`, analysisID,
		); err != nil {
			return fmt.Errorf("analysis: ganti unsur pelanggaran: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM case_analysis_ethics_violations WHERE analysis_id = $1`, analysisID,
		); err != nil {
			return fmt.Errorf("analysis: ganti unsur pelanggaran kode etik: %w", err)
		}
		for _, violationID := range input.ViolationIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO case_analysis_violations (analysis_id, violation_id)
				VALUES ($1, $2)`,
				analysisID, violationID,
			); err != nil {
				return fmt.Errorf("analysis: simpan unsur pelanggaran: %w", err)
			}
		}
		for _, ethicsID := range input.EthicsViolationIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO case_analysis_ethics_violations (analysis_id, ethics_violation_id)
				VALUES ($1, $2)`,
				analysisID, ethicsID,
			); err != nil {
				return fmt.Errorf("analysis: simpan unsur pelanggaran kode etik: %w", err)
			}
		}

		if _, err := tx.Exec(ctx,
			`DELETE FROM case_analysis_sanctions WHERE analysis_id = $1`, analysisID,
		); err != nil {
			return fmt.Errorf("analysis: ganti sanksi: %w", err)
		}
		for _, sanctionID := range input.SanctionIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO case_analysis_sanctions (analysis_id, sanction_id)
				VALUES ($1, $2)`,
				analysisID, sanctionID,
			); err != nil {
				return fmt.Errorf("analysis: simpan sanksi: %w", err)
			}
		}

		if _, err := tx.Exec(ctx,
			`DELETE FROM case_analysis_factors WHERE analysis_id = $1`, analysisID,
		); err != nil {
			return fmt.Errorf("analysis: ganti faktor: %w", err)
		}
		for _, factor := range input.Factors {
			if _, err := tx.Exec(ctx, `
				INSERT INTO case_analysis_factors (analysis_id, factor_id, evidence_note)
				VALUES ($1, $2, $3)`,
				analysisID, factor.FactorID, nullIfEmpty(factor.EvidenceNote),
			); err != nil {
				return fmt.Errorf("analysis: simpan faktor: %w", err)
			}
		}

		if _, err := tx.Exec(ctx,
			`DELETE FROM case_analysis_factors_custom WHERE analysis_id = $1`, analysisID,
		); err != nil {
			return fmt.Errorf("analysis: ganti faktor tambahan: %w", err)
		}
		for _, factor := range input.CustomFactors {
			if _, err := tx.Exec(ctx, `
				INSERT INTO case_analysis_factors_custom (analysis_id, kind, label, evidence_note)
				VALUES ($1, $2, $3, $4)`,
				analysisID, factor.Kind, factor.Label, nullIfEmpty(factor.EvidenceNote),
			); err != nil {
				return fmt.Errorf("analysis: simpan faktor tambahan: %w", err)
			}
		}

		if _, err := tx.Exec(ctx,
			`DELETE FROM case_analysis_sanctions_custom WHERE analysis_id = $1`, analysisID,
		); err != nil {
			return fmt.Errorf("analysis: ganti sanksi tambahan: %w", err)
		}
		for _, sanction := range input.CustomSanctions {
			if _, err := tx.Exec(ctx, `
				INSERT INTO case_analysis_sanctions_custom (analysis_id, label, severity)
				VALUES ($1, $2, NULLIF($3, ''))`,
				analysisID, sanction.Label, sanction.Severity,
			); err != nil {
				return fmt.Errorf("analysis: simpan sanksi tambahan: %w", err)
			}
		}

		if _, err := tx.Exec(ctx,
			`DELETE FROM case_analysis_followups WHERE analysis_id = $1`, analysisID,
		); err != nil {
			return fmt.Errorf("analysis: ganti tindak lanjut: %w", err)
		}
		for _, followupID := range input.FollowupIDs {
			if _, err := tx.Exec(ctx, `
				INSERT INTO case_analysis_followups (analysis_id, followup_id)
				VALUES ($1, $2)`,
				analysisID, followupID,
			); err != nil {
				return fmt.Errorf("analysis: simpan tindak lanjut: %w", err)
			}
		}

		if err := s.audit.Log(ctx, tx, audit.Event{
			ActorType: audit.ActorUser,
			UserID:    &actor.UserID,
			Action:    audit.ActionAnalysisSaved,
			Entity:    "report",
			EntityID:  &reportID,
			IP:        ip,
			Detail: map[string]any{
				"party_id":             input.PartyID,
				"outcome":              input.Outcome,
				"track":                input.Track,
				"violation_ids":        input.ViolationIDs,
				"ethics_violation_ids": input.EthicsViolationIDs,
				"sanction_id":          primarySanctionID,
				"sanction_ids":         input.SanctionIDs,
				"custom_factors":       input.CustomFactors,
				"custom_sanctions":     input.CustomSanctions,
			},
		}); err != nil {
			return err
		}

		loaded, err := loadAnalysisByID(ctx, tx, reportID, analysisID)
		if err != nil {
			return err
		}
		view = loaded
		return nil
	})
	if err != nil {
		return AnalysisView{}, err
	}
	return view, nil
}

// validateTrackMaster memastikan seluruh unsur pelanggaran terpilih ada di
// master dan berasal dari versi regulasi yang sama; mengembalikan versi
// snapshot analisis.
func validateTrackMaster(ctx context.Context, q db.DBTX, input AnalysisInput) (string, error) {
	ids := input.ViolationIDs
	field := "violation_ids"
	query := `
		SELECT ver.id
		FROM ppkpt_master.violations v
		JOIN ppkpt_master.clauses c ON c.id = v.clause_id
		JOIN ppkpt_master.versions ver ON ver.id = c.version_id
		WHERE v.id = $1`
	notFoundMsg := "Unsur pelanggaran PPKPT tidak dikenal."
	if input.Track == TrackKodeEtik {
		ids = input.EthicsViolationIDs
		field = "ethics_violation_ids"
		query = `
			SELECT ver.id
			FROM ppkpt_master.ethics_violations e
			JOIN ppkpt_master.clauses c ON c.id = e.clause_id
			JOIN ppkpt_master.versions ver ON ver.id = c.version_id
			WHERE e.id = $1`
		notFoundMsg = "Unsur pelanggaran Kode Etik tidak dikenal."
	}
	var versionID string
	for i, id := range ids {
		var itemVersion string
		err := q.QueryRow(ctx, query, id).Scan(&itemVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", fieldValidation(fmt.Sprintf("%s[%d]", field, i), notFoundMsg)
		}
		if err != nil {
			return "", fmt.Errorf("analysis: baca master pelanggaran: %w", err)
		}
		if versionID == "" {
			versionID = itemVersion
			continue
		}
		if versionID != itemVersion {
			return "", fieldValidation("master_version_id", "Seluruh unsur pelanggaran harus berasal dari versi regulasi yang sama.")
		}
	}
	return versionID, nil
}

func validateSanction(ctx context.Context, q db.DBTX, input AnalysisInput) error {
	if input.Outcome == OutcomeTidakTerbukti {
		if len(input.SanctionIDs) > 0 || len(input.CustomSanctions) > 0 {
			return fieldValidation("sanction_ids", "Kasus tidak terbukti tidak menampilkan sanksi.")
		}
		return nil
	}
	// Sanksi tambahan (teks bebas) dihitung sebagai sanksi terpilih untuk
	// kewajiban minimal satu sanksi pada jalur PPKPT.
	if input.Track == TrackPPKPT && len(input.SanctionIDs) == 0 && len(input.CustomSanctions) == 0 {
		return fieldValidation("sanction_ids", "Pilih minimal satu sanksi PPKPT untuk terlapor yang terbukti.")
	}

	expectedTrack := TrackPPKPT
	if input.Track == TrackKodeEtik {
		expectedTrack = TrackKodeEtik
	}
	for i, sanctionID := range input.SanctionIDs {
		var sanctionTrack string
		err := q.QueryRow(ctx, `
			SELECT COALESCE(track, '')
			FROM ppkpt_master.sanctions
			WHERE id = $1`, sanctionID,
		).Scan(&sanctionTrack)
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldValidation(fmt.Sprintf("sanction_ids[%d]", i), "Sanksi tidak dikenal.")
		}
		if err != nil {
			return fmt.Errorf("analysis: baca master sanksi: %w", err)
		}
		if sanctionTrack != expectedTrack {
			return fieldValidation(fmt.Sprintf("sanction_ids[%d]", i), "Sanksi tidak sesuai jalur analisis.")
		}
	}

	// actor_role sanksi tidak lagi dicocokkan paksa dengan parties.category:
	// kategori terlapor dari form pelapor boleh kosong dan Satgas memilih
	// langsung dari daftar sanksi master yang dikelompokkan per role.
	return nil
}

func validateFactors(ctx context.Context, q db.DBTX, factors []FactorRequest) error {
	for i, factor := range factors {
		var exists bool
		err := q.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM ppkpt_master.factors WHERE id = $1)`,
			factor.FactorID,
		).Scan(&exists)
		if err != nil {
			return fmt.Errorf("analysis: baca master faktor: %w", err)
		}
		if !exists {
			return fieldValidation(fmt.Sprintf("factors[%d].factor_id", i), "Faktor tidak dikenal.")
		}
	}
	return nil
}

func validateFollowups(ctx context.Context, q db.DBTX, outcome string, followupIDs []string) error {
	for i, followupID := range followupIDs {
		var followupOutcome string
		err := q.QueryRow(ctx, `
			SELECT COALESCE(outcome, '')
			FROM ppkpt_master.followups
			WHERE id = $1`, followupID,
		).Scan(&followupOutcome)
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldValidation(fmt.Sprintf("followup_ids[%d]", i), "Tindak lanjut tidak dikenal.")
		}
		if err != nil {
			return fmt.Errorf("analysis: baca master tindak lanjut: %w", err)
		}
		if followupOutcome != outcome {
			return fieldValidation(fmt.Sprintf("followup_ids[%d]", i), "Tindak lanjut tidak sesuai outcome analisis.")
		}
		// Revisi R24: analisis per terlapor hanya memuat followup yang melekat
		// pada terlapor (R04 untuk terbukti; R01–R03 untuk tidak terbukti).
		// R05–R08 adalah tindak lanjut tingkat kasus di kesimpulan.
		if !master.IsTerlaporFollowup(outcome, followupID) {
			return fieldValidation(fmt.Sprintf("followup_ids[%d]", i), "Tindak lanjut ini dicatat pada kesimpulan tingkat kasus, bukan analisis per terlapor.")
		}
	}
	return nil
}

// ListAnalyses mengembalikan seluruh analisis kasus beserta status kelengkapan
// per terlapor.
func (s *Service) ListAnalyses(
	ctx context.Context,
	actor Actor,
	reportID int64,
) (AnalysesResponse, error) {
	if actor.Role != auth.RoleSatgas {
		return AnalysesResponse{}, httpx.ErrForbidden()
	}
	if _, err := s.requireReadableCase(ctx, s.pool, reportID, actor.UserID); err != nil {
		return AnalysesResponse{}, err
	}

	analyses, err := LoadViews(ctx, s.pool, reportID)
	if err != nil {
		return AnalysesResponse{}, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, COALESCE(name, ''), COALESCE(category, '')
		FROM parties
		WHERE report_id = $1 AND party_type = 'TERLAPOR'
		ORDER BY id`, reportID)
	if err != nil {
		return AnalysesResponse{}, fmt.Errorf("analysis: baca daftar terlapor: %w", err)
	}
	defer rows.Close()

	analyzed := make(map[int64]bool, len(analyses))
	for _, item := range analyses {
		analyzed[item.PartyID] = true
	}
	terlapor := make([]TerlaporStatus, 0, 4)
	analyzedCount := 0
	for rows.Next() {
		var item TerlaporStatus
		if err := rows.Scan(&item.PartyID, &item.Name, &item.Category); err != nil {
			return AnalysesResponse{}, fmt.Errorf("analysis: baca daftar terlapor: %w", err)
		}
		item.Analyzed = analyzed[item.PartyID]
		if item.Analyzed {
			analyzedCount++
		}
		terlapor = append(terlapor, item)
	}
	if err := rows.Err(); err != nil {
		return AnalysesResponse{}, fmt.Errorf("analysis: iterasi daftar terlapor: %w", err)
	}

	return AnalysesResponse{
		Analyses:      analyses,
		Items:         analyses,
		Terlapor:      terlapor,
		AnalyzedCount: analyzedCount,
		TotalTerlapor: len(terlapor),
		Complete:      analyzedCount == len(terlapor),
	}, nil
}

func nullIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
