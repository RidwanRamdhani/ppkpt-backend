-- Revisi lanjutan Fase 3: Satgas dapat memilih lebih dari satu alternatif
-- sanksi master untuk satu analisis terlapor (checkbox multi-select).
-- Kolom lama case_analyses.sanction_id dipertahankan sebagai kompatibilitas
-- dan diisi sanksi pertama yang dipilih.

CREATE TABLE case_analysis_sanctions (
  analysis_id BIGINT NOT NULL REFERENCES case_analyses(id) ON DELETE CASCADE,
  sanction_id TEXT NOT NULL REFERENCES ppkpt_master.sanctions(id),
  PRIMARY KEY (analysis_id, sanction_id)
);
CREATE INDEX idx_case_analysis_sanctions_sanction
  ON case_analysis_sanctions(sanction_id);

INSERT INTO case_analysis_sanctions (analysis_id, sanction_id)
SELECT id, sanction_id
FROM case_analyses
WHERE sanction_id IS NOT NULL
ON CONFLICT DO NOTHING;
