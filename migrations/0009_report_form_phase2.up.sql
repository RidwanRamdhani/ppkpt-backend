-- Fase 2 revisi (Form pelaporan): #2/#5, #3, #4, #18.
-- Keputusan: docs/FASE2_REVISI_IMPLEMENTATION.md, R10-R15 di docs/DECISIONS.md.
-- Golang-migrate membungkus tiap migrasi dalam satu transaksi.

-- ============================================================================
-- A. #2/#5 — jenis dugaan many-to-many ke master (R13, R15)
-- ============================================================================
-- Pivot baru menunjuk ke master immutable ppkpt_master.violations (6 jenis
-- yang sudah tertaut pasal PM55). Tabel lama violation_types dan
-- report_violation_types sengaja TIDAK dihapus (backlog #2).

CREATE TABLE report_violations (
  report_id    BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  violation_id TEXT   NOT NULL REFERENCES ppkpt_master.violations(id),
  PRIMARY KEY (report_id, violation_id)
);

-- Migrasi data single-value lama: kode 0001 -> ID master.
-- Hanya dua kode yang berbeda; empat lainnya sudah sama.
INSERT INTO report_violations (report_id, violation_id)
SELECT rvt.report_id,
       CASE vt.code
         WHEN 'DISKRIMINASI_INTOLERANSI' THEN 'DISKRIMINASI'
         WHEN 'KEBIJAKAN_KEKERASAN'      THEN 'KEBIJAKAN'
         ELSE vt.code
       END
FROM report_violation_types rvt
JOIN violation_types vt ON vt.id = rvt.violation_type_id
ON CONFLICT DO NOTHING;

-- ============================================================================
-- B. #3 — kronologis terstruktur; setara "laporan_timeline" pada backlog (R13, R12)
-- ============================================================================
CREATE TABLE report_timelines (
  id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  report_id   BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  occurred_on DATE  NOT NULL,
  description TEXT  NOT NULL,
  seq         SMALLINT NOT NULL,
  UNIQUE (report_id, seq)
);
CREATE INDEX idx_report_timelines_report ON report_timelines(report_id, occurred_on);

-- R12: textarea kronologi bebas keluar dari kontrak input, digantikan
-- timeline di atas. Kolom dan data lama tetap; hanya nullability dilonggarkan
-- agar laporan baru tidak wajib mengisi kolom legacy.
ALTER TABLE reports ALTER COLUMN chronology DROP NOT NULL;

-- ============================================================================
-- C. #4 — bukti berupa tautan; setara "laporan_bukti" pada backlog (R10, R13)
-- ============================================================================
CREATE TABLE report_evidence_links (
  id        BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  report_id BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  url       VARCHAR(2048) NOT NULL CHECK (url ~* '^https?://[^\s]+$'),
  note      VARCHAR(500)
);
CREATE INDEX idx_report_evidence_links_report ON report_evidence_links(report_id);

-- ============================================================================
-- D. #18 — saksi pada laporan; setara "laporan_saksi" pada backlog (R13)
-- ============================================================================
CREATE TABLE report_witnesses (
  id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  report_id   BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  name        VARCHAR(100) NOT NULL,
  contact     VARCHAR(120),
  involvement VARCHAR(100),
  note        TEXT
);
CREATE INDEX idx_report_witnesses_report ON report_witnesses(report_id);
