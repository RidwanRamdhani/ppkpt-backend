-- Fase 3 revisi (penanganan kasus): #10, #17, #20, dan Diagram analisis per
-- terlapor. Keputusan R17-R22 (docs/DECISIONS.md bagian G).
--
-- Catatan: #19 (pemantauan pemulihan) sengaja tidak mengubah skema (R17).
-- CHECK reports.status yang masih memuat 'PEMANTAUAN' dipertahankan agar
-- data lama tetap valid.

-- ============================================================================
-- A. Hasil penelaahan sebagai enum (revisi #10, R18).
-- ============================================================================
ALTER TABLE review_notes
  ADD COLUMN result VARCHAR(15),
  ADD CONSTRAINT review_notes_result_check
    CHECK (result IN ('DILANJUTKAN','DITUTUP'));

-- Backfill deterministik dari status_history (R18): kolom tetap nullable
-- untuk kasus yang masih berjalan di PENELAAHAN.
UPDATE review_notes rn
SET result = 'DILANJUTKAN'
WHERE rn.result IS NULL
  AND EXISTS (SELECT 1 FROM status_history sh
              WHERE sh.report_id = rn.report_id
                AND sh.to_status = 'PEMERIKSAAN');

UPDATE review_notes rn
SET result = 'DITUTUP'
WHERE rn.result IS NULL
  AND EXISTS (SELECT 1 FROM status_history sh
              WHERE sh.report_id = rn.report_id
                AND sh.to_status = 'SELESAI');

-- ============================================================================
-- B. Tipe pihak diperiksa + tautan saksi (revisi #17).
-- ============================================================================
ALTER TABLE session_participants
  ADD COLUMN exam_type VARCHAR(10),
  ADD CONSTRAINT session_participants_exam_type_check
    CHECK (exam_type IN ('TERLAPOR','KORBAN','SAKSI','AHLI'));

-- Backfill deterministik: tipe peserta lama = tipe pihaknya.
UPDATE session_participants sp
SET exam_type = p.party_type
FROM parties p
WHERE p.id = sp.party_id;

ALTER TABLE session_participants ALTER COLUMN exam_type SET NOT NULL;

-- Tautan baris parties(SAKSI) ke saksi laporan; UNIQUE menjadikan
-- materialisasi idempoten.
ALTER TABLE parties
  ADD COLUMN witness_id BIGINT REFERENCES report_witnesses(id)
    ON DELETE SET NULL,
  ADD CONSTRAINT parties_witness_id_unique UNIQUE (witness_id);

-- ============================================================================
-- C. Rekomendasi dari master followups (revisi #20, R19).
-- CHECK kategori/severity lama TETAP: NULL lolos CHECK di Postgres, sehingga
-- baris lama tak tersentuh dan baris baru boleh tanpa keduanya.
-- ============================================================================
ALTER TABLE recommendations
  ALTER COLUMN category DROP NOT NULL,
  ALTER COLUMN severity DROP NOT NULL,
  ADD COLUMN followup_id TEXT REFERENCES ppkpt_master.followups(id),
  ADD CONSTRAINT recommendations_source_check
    CHECK (followup_id IS NOT NULL
           OR (category IS NOT NULL AND severity IS NOT NULL));

-- ============================================================================
-- D. Hasil analisis per terlapor (Diagram alur rekomendasi Satgas).
-- "Dasar hukum" TIDAK disimpan duplikat: diturunkan saat dibaca dari
-- violation/ethics_violation -> clause -> regulation; snapshot versi
-- tetap eksplisit agar keputusan bisa diaudit (R20).
-- ============================================================================
CREATE TABLE case_analyses (
  id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  report_id BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  party_id BIGINT NOT NULL REFERENCES parties(id),
  outcome VARCHAR(15) NOT NULL CHECK (outcome IN ('TERBUKTI','TIDAK_TERBUKTI')),
  track VARCHAR(10) NOT NULL CHECK (track IN ('PPKPT','KODE_ETIK')),
  violation_id TEXT REFERENCES ppkpt_master.violations(id),
  ethics_violation_id TEXT REFERENCES ppkpt_master.ethics_violations(id),
  sanction_id TEXT REFERENCES ppkpt_master.sanctions(id),
  deliberation_note TEXT,
  master_version_id TEXT REFERENCES ppkpt_master.versions(id),
  created_by BIGINT NOT NULL REFERENCES users(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (report_id, party_id),
  CHECK (track <> 'PPKPT' OR (violation_id IS NOT NULL AND ethics_violation_id IS NULL)),
  CHECK (track <> 'KODE_ETIK' OR (ethics_violation_id IS NOT NULL AND violation_id IS NULL))
);
CREATE INDEX idx_case_analyses_report ON case_analyses(report_id);

CREATE TABLE case_analysis_factors (
  analysis_id BIGINT NOT NULL REFERENCES case_analyses(id) ON DELETE CASCADE,
  factor_id TEXT NOT NULL REFERENCES ppkpt_master.factors(id),
  evidence_note TEXT,
  PRIMARY KEY (analysis_id, factor_id)
);

CREATE TABLE case_analysis_followups (
  analysis_id BIGINT NOT NULL REFERENCES case_analyses(id) ON DELETE CASCADE,
  followup_id TEXT NOT NULL REFERENCES ppkpt_master.followups(id),
  PRIMARY KEY (analysis_id, followup_id)
);
