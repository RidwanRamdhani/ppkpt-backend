-- Faktor & sanksi tambahan (teks bebas) pada analisis per terlapor.
-- Entri custom hidup per analisis per kasus dan tidak mengubah master regulasi
-- yang immutable. Batas maksimal 5 baris per grup divalidasi di aplikasi
-- (internal/analysis/input.go). severity sanksi custom opsional: bila kosong
-- entri tidak dihitung pada distribusi tingkat sanksi dashboard.

CREATE TABLE case_analysis_factors_custom (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  analysis_id   BIGINT NOT NULL REFERENCES case_analyses(id) ON DELETE CASCADE,
  kind          VARCHAR(12) NOT NULL CHECK (kind IN ('MITIGATING', 'AGGRAVATING')),
  label         VARCHAR(200) NOT NULL,
  evidence_note TEXT,
  UNIQUE (analysis_id, kind, label)
);
CREATE INDEX idx_case_analysis_factors_custom_analysis
  ON case_analysis_factors_custom(analysis_id);

CREATE TABLE case_analysis_sanctions_custom (
  id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  analysis_id BIGINT NOT NULL REFERENCES case_analyses(id) ON DELETE CASCADE,
  label       VARCHAR(200) NOT NULL,
  severity    VARCHAR(10) CHECK (severity IN ('RINGAN', 'SEDANG', 'BERAT')),
  UNIQUE (analysis_id, label)
);
CREATE INDEX idx_case_analysis_sanctions_custom_analysis
  ON case_analysis_sanctions_custom(analysis_id);
