package analysis

import (
	"fmt"
	"unicode/utf8"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

const (
	OutcomeTerbukti      = "TERBUKTI"
	OutcomeTidakTerbukti = "TIDAK_TERBUKTI"

	TrackPPKPT    = "PPKPT"
	TrackKodeEtik = "KODE_ETIK"

	maxDeliberationRunes = 5_000
	maxEvidenceNoteRunes = 5_000

	// Entri tambahan (teks bebas) di luar master regulasi.
	maxCustomFactorsPerGroup = 5
	maxCustomSanctions       = 5
	maxCustomLabelRunes      = 200
)

var (
	validOutcomes = map[string]struct{}{
		OutcomeTerbukti:      {},
		OutcomeTidakTerbukti: {},
	}
	validTracks = map[string]struct{}{
		TrackPPKPT:    {},
		TrackKodeEtik: {},
	}
	validFactorKinds = map[string]struct{}{
		FactorMitigating:  {},
		FactorAggravating: {},
	}
	validSeverities = map[string]struct{}{
		SeverityRingan: {},
		SeveritySedang: {},
		SeverityBerat:  {},
	}
)

const (
	// FactorMitigating dan FactorAggravating mengikuti nilai kind master faktor.
	FactorMitigating  = "MITIGATING"
	FactorAggravating = "AGGRAVATING"

	SeverityRingan = "RINGAN"
	SeveritySedang = "SEDANG"
	SeverityBerat  = "BERAT"
)

// FactorRequest adalah satu faktor meringankan/memberatkan beserta bukti.
type FactorRequest struct {
	FactorID     string `json:"factor_id"`
	EvidenceNote string `json:"evidence_note"`
}

// CustomFactorRequest adalah faktor meringankan/memberatkan teks bebas di
// luar master regulasi. Kind mengikuti master: MITIGATING atau AGGRAVATING.
type CustomFactorRequest struct {
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	EvidenceNote string `json:"evidence_note"`
}

// CustomSanctionRequest adalah sanksi teks bebas di luar master regulasi.
// Severity opsional (RINGAN/SEDANG/BERAT); kosong berarti tidak dihitung di
// distribusi tingkat sanksi dashboard.
type CustomSanctionRequest struct {
	Label    string `json:"label"`
	Severity string `json:"severity"`
}

// AnalysisRequest adalah body PUT /api/cases/{id}/analyses.
// Sejak R25 unsur pelanggaran dikirim sebagai array (violation_ids /
// ethics_violation_ids); field tunggal lama tetap diterima sebagai satu item.
type AnalysisRequest struct {
	PartyID            int64           `json:"party_id"`
	Outcome            string          `json:"outcome"`
	Track              string          `json:"track"`
	ViolationID        string          `json:"violation_id"`
	ViolationIDs       []string        `json:"violation_ids"`
	EthicsViolationID  string          `json:"ethics_violation_id"`
	EthicsViolationIDs []string        `json:"ethics_violation_ids"`
	SanctionID         string          `json:"sanction_id"`
	SanctionIDs        []string        `json:"sanction_ids"`
	DeliberationNote   string          `json:"deliberation_note"`
	MasterVersionID    string                  `json:"master_version_id"`
	Factors            []FactorRequest         `json:"factors"`
	CustomFactors      []CustomFactorRequest   `json:"custom_factors"`
	CustomSanctions    []CustomSanctionRequest `json:"custom_sanctions"`
	FollowupIDs        []string                `json:"followup_ids"`
}

// AnalysisInput adalah analisis yang sudah divalidasi secara struktural.
type AnalysisInput struct {
	PartyID            int64
	Outcome            string
	Track              string
	ViolationIDs       []string
	EthicsViolationIDs []string
	SanctionIDs        []string
	DeliberationNote   string
	MasterVersionID    string
	Factors            []FactorRequest
	CustomFactors      []CustomFactorRequest
	CustomSanctions    []CustomSanctionRequest
	FollowupIDs        []string
}

// Validate menormalkan dan memeriksa aturan struktural analisis. Validasi
// keberadaan master dan kepemilikan pihak dilakukan di service (DB).
func (r AnalysisRequest) Validate() (AnalysisInput, *httpx.AppError) {
	fields := make(map[string]string)

	if r.PartyID <= 0 {
		fields["party_id"] = "Pihak yang dianalisis wajib dipilih."
	}

	outcome := trimText(r.Outcome)
	if _, ok := validOutcomes[outcome]; !ok {
		fields["outcome"] = "Nilai harus TERBUKTI atau TIDAK_TERBUKTI."
	}

	track := trimText(r.Track)
	if _, ok := validTracks[track]; !ok {
		fields["track"] = "Nilai harus PPKPT atau KODE_ETIK."
	}

	violationIDs := mergeMasterIDs(fields, trimText(r.ViolationID), r.ViolationIDs,
		"violation_ids", "Kode unsur pelanggaran PPKPT", "Unsur pelanggaran PPKPT tidak boleh duplikat.")
	ethicsIDs := mergeMasterIDs(fields, trimText(r.EthicsViolationID), r.EthicsViolationIDs,
		"ethics_violation_ids", "Kode unsur pelanggaran Kode Etik", "Unsur pelanggaran Kode Etik tidak boleh duplikat.")
	switch track {
	case TrackPPKPT:
		if len(violationIDs) == 0 {
			fields["violation_ids"] = "Pilih minimal satu unsur pelanggaran PPKPT."
		}
		if len(ethicsIDs) != 0 {
			fields["ethics_violation_ids"] = "Jalur PPKPT tidak boleh memakai unsur Kode Etik."
		}
	case TrackKodeEtik:
		if len(ethicsIDs) == 0 {
			fields["ethics_violation_ids"] = "Pilih minimal satu unsur pelanggaran Kode Etik."
		}
		if len(violationIDs) != 0 {
			fields["violation_ids"] = "Jalur Kode Etik tidak boleh memakai unsur PPKPT."
		}
	}

	sanctionIDs := make([]string, 0, len(r.SanctionIDs)+1)
	seenSanctions := make(map[string]struct{}, len(r.SanctionIDs)+1)
	if single := trimText(r.SanctionID); single != "" {
		seenSanctions[single] = struct{}{}
		sanctionIDs = append(sanctionIDs, single)
	}
	for i, raw := range r.SanctionIDs {
		id := trimText(raw)
		if id == "" {
			fields[fmt.Sprintf("sanction_ids[%d]", i)] = "Kode sanksi wajib diisi."
			continue
		}
		if _, duplicate := seenSanctions[id]; duplicate {
			fields["sanction_ids"] = "Sanksi tidak boleh duplikat."
			continue
		}
		seenSanctions[id] = struct{}{}
		sanctionIDs = append(sanctionIDs, id)
	}

	deliberation := trimText(r.DeliberationNote)
	maxRunesField(fields, "deliberation_note", deliberation, maxDeliberationRunes)

	factors := make([]FactorRequest, 0, len(r.Factors))
	seenFactors := make(map[string]struct{}, len(r.Factors))
	for i, factor := range r.Factors {
		factorID := trimText(factor.FactorID)
		evidence := trimText(factor.EvidenceNote)
		prefix := fmt.Sprintf("factors[%d].", i)
		if factorID == "" {
			fields[prefix+"factor_id"] = "Faktor wajib dipilih."
			continue
		}
		if _, duplicate := seenFactors[factorID]; duplicate {
			fields[prefix+"factor_id"] = "Faktor tidak boleh duplikat."
			continue
		}
		seenFactors[factorID] = struct{}{}
		maxRunesField(fields, prefix+"evidence_note", evidence, maxEvidenceNoteRunes)
		factors = append(factors, FactorRequest{FactorID: factorID, EvidenceNote: evidence})
	}

	// Faktor tambahan (teks bebas): multiple per jenis, maks 5 per jenis,
	// unik per (kind, label) — sama dengan UNIQUE di tabel.
	customFactors := make([]CustomFactorRequest, 0, len(r.CustomFactors))
	seenCustomFactors := make(map[string]struct{}, len(r.CustomFactors))
	customFactorCount := make(map[string]int, 2)
	for i, factor := range r.CustomFactors {
		prefix := fmt.Sprintf("custom_factors[%d].", i)
		kind := trimText(factor.Kind)
		label := trimText(factor.Label)
		evidence := trimText(factor.EvidenceNote)
		if _, ok := validFactorKinds[kind]; !ok {
			fields[prefix+"kind"] = "Jenis faktor harus MITIGATING atau AGGRAVATING."
		} else {
			customFactorCount[kind]++
			if customFactorCount[kind] > maxCustomFactorsPerGroup {
				fields[prefix+"kind"] = fmt.Sprintf("Maksimal %d faktor tambahan per jenis.", maxCustomFactorsPerGroup)
			}
		}
		if label == "" {
			fields[prefix+"label"] = "Nama faktor tambahan wajib diisi."
		} else {
			maxRunesField(fields, prefix+"label", label, maxCustomLabelRunes)
		}
		key := kind + "\x00" + label
		if _, duplicate := seenCustomFactors[key]; duplicate {
			fields[prefix+"label"] = "Faktor tambahan tidak boleh duplikat."
		} else {
			seenCustomFactors[key] = struct{}{}
		}
		maxRunesField(fields, prefix+"evidence_note", evidence, maxEvidenceNoteRunes)
		customFactors = append(customFactors, CustomFactorRequest{Kind: kind, Label: label, EvidenceNote: evidence})
	}

	// Sanksi tambahan (teks bebas): multiple, maks 5, unik per label.
	customSanctions := make([]CustomSanctionRequest, 0, len(r.CustomSanctions))
	seenCustomSanctions := make(map[string]struct{}, len(r.CustomSanctions))
	for i, sanction := range r.CustomSanctions {
		prefix := fmt.Sprintf("custom_sanctions[%d].", i)
		label := trimText(sanction.Label)
		severity := trimText(sanction.Severity)
		if i >= maxCustomSanctions {
			fields[prefix+"label"] = fmt.Sprintf("Maksimal %d sanksi tambahan.", maxCustomSanctions)
		}
		if label == "" {
			fields[prefix+"label"] = "Nama sanksi tambahan wajib diisi."
		} else {
			maxRunesField(fields, prefix+"label", label, maxCustomLabelRunes)
		}
		if severity != "" {
			if _, ok := validSeverities[severity]; !ok {
				fields[prefix+"severity"] = "Tingkat sanksi harus RINGAN, SEDANG, atau BERAT."
			}
		}
		if _, duplicate := seenCustomSanctions[label]; duplicate {
			fields[prefix+"label"] = "Sanksi tambahan tidak boleh duplikat."
		} else {
			seenCustomSanctions[label] = struct{}{}
		}
		customSanctions = append(customSanctions, CustomSanctionRequest{Label: label, Severity: severity})
	}

	followups := make([]string, 0, len(r.FollowupIDs))
	seenFollowups := make(map[string]struct{}, len(r.FollowupIDs))
	for i, raw := range r.FollowupIDs {
		id := trimText(raw)
		if id == "" {
			fields[fmt.Sprintf("followup_ids[%d]", i)] = "Kode tindak lanjut wajib diisi."
			continue
		}
		if _, duplicate := seenFollowups[id]; duplicate {
			fields["followup_ids"] = "Tindak lanjut tidak boleh duplikat."
			continue
		}
		seenFollowups[id] = struct{}{}
		followups = append(followups, id)
	}
	if len(r.FollowupIDs) == 0 {
		fields["followup_ids"] = "Pilih minimal satu rekomendasi Satgas."
	}

	if len(fields) > 0 {
		appErr := httpx.ErrValidation("Data analisis belum lengkap atau tidak valid.")
		appErr.Fields = fields
		return AnalysisInput{}, appErr
	}
	return AnalysisInput{
		PartyID:            r.PartyID,
		Outcome:            outcome,
		Track:              track,
		ViolationIDs:       violationIDs,
		EthicsViolationIDs: ethicsIDs,
		SanctionIDs:        sanctionIDs,
		DeliberationNote:   deliberation,
		MasterVersionID:    trimText(r.MasterVersionID),
		Factors:            factors,
		CustomFactors:      customFactors,
		CustomSanctions:    customSanctions,
		FollowupIDs:        followups,
	}, nil
}

// mergeMasterIDs menggabungkan field tunggal lama (mis. violation_id) dengan
// array baru (mis. violation_ids) sebagai satu daftar unik. Field tunggal
// ditempatkan pertama agar kompatibel dengan perilaku sebelum R25.
func mergeMasterIDs(fields map[string]string, single string, rawIDs []string, field, itemLabel, duplicateMsg string) []string {
	ids := make([]string, 0, len(rawIDs)+1)
	seen := make(map[string]struct{}, len(rawIDs)+1)
	add := func(id string) {
		if _, duplicate := seen[id]; duplicate {
			fields[field] = duplicateMsg
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if single != "" {
		add(single)
	}
	for i, raw := range rawIDs {
		id := trimText(raw)
		if id == "" {
			fields[fmt.Sprintf("%s[%d]", field, i)] = itemLabel + " wajib diisi."
			continue
		}
		add(id)
	}
	return ids
}

func maxRunesField(fields map[string]string, field, value string, limit int) {
	if utf8.RuneCountInString(value) > limit {
		fields[field] = fmt.Sprintf("Maksimal %d karakter.", limit)
	}
}
