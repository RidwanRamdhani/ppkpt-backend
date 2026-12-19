-- Revisi R25: Satgas dapat memilih lebih dari satu unsur pelanggaran master
-- untuk satu analisis terlapor (checkbox multi-select), baik jalur PPKPT
-- maupun Kode Etik. Kolom lama case_analyses.violation_id /
-- ethics_violation_id dipertahankan sebagai kompatibilitas dan diisi unsur
-- pertama yang dipilih.

CREATE TABLE case_analysis_violations (
  analysis_id BIGINT NOT NULL REFERENCES case_analyses(id) ON DELETE CASCADE,
  violation_id TEXT NOT NULL REFERENCES ppkpt_master.violations(id),
  PRIMARY KEY (analysis_id, violation_id)
);
CREATE INDEX idx_case_analysis_violations_violation
  ON case_analysis_violations(violation_id);

CREATE TABLE case_analysis_ethics_violations (
  analysis_id BIGINT NOT NULL REFERENCES case_analyses(id) ON DELETE CASCADE,
  ethics_violation_id TEXT NOT NULL REFERENCES ppkpt_master.ethics_violations(id),
  PRIMARY KEY (analysis_id, ethics_violation_id)
);
CREATE INDEX idx_case_analysis_ethics_violations_violation
  ON case_analysis_ethics_violations(ethics_violation_id);

INSERT INTO case_analysis_violations (analysis_id, violation_id)
SELECT id, violation_id
FROM case_analyses
WHERE violation_id IS NOT NULL
ON CONFLICT DO NOTHING;

INSERT INTO case_analysis_ethics_violations (analysis_id, ethics_violation_id)
SELECT id, ethics_violation_id
FROM case_analyses
WHERE ethics_violation_id IS NOT NULL
ON CONFLICT DO NOTHING;
