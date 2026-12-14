-- Kebalikan 0010: pulihkan tabel kronologi seperti migrasi 0009.
DROP INDEX IF EXISTS idx_incidents_report;

CREATE TABLE IF NOT EXISTS report_timelines (
  id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  report_id   BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  occurred_on DATE  NOT NULL,
  description TEXT  NOT NULL,
  seq         SMALLINT NOT NULL,
  UNIQUE (report_id, seq)
);
CREATE INDEX IF NOT EXISTS idx_report_timelines_report ON report_timelines(report_id, occurred_on);
