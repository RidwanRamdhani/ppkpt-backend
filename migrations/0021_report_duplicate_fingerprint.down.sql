-- Kebalikan migrasi 0021_report_duplicate_fingerprint.
DROP INDEX IF EXISTS idx_reports_fingerprint;
ALTER TABLE reports
  DROP COLUMN IF EXISTS possible_duplicate_of,
  DROP COLUMN IF EXISTS content_fingerprint;
