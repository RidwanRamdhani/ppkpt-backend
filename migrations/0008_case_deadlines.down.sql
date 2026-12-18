-- Kembalikan konfigurasi durasi global per tahap seperti migrasi 0006.

CREATE TABLE stage_deadlines (
  stage         VARCHAR(30) PRIMARY KEY,
  duration_days INT NOT NULL CHECK (duration_days BETWEEN 1 AND 365),
  updated_by    BIGINT REFERENCES users(id),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

INSERT INTO stage_deadlines (stage, duration_days) VALUES
  ('PENELAAHAN', 7),
  ('PEMERIKSAAN', 30);

CREATE FUNCTION reports_set_stage_deadlines() RETURNS trigger AS $$
BEGIN
  IF NEW.review_due_at IS NULL THEN
    NEW.review_due_at := NEW.created_at + make_interval(
      days => (SELECT duration_days FROM stage_deadlines WHERE stage = 'PENELAAHAN'));
  END IF;
  IF NEW.exam_due_at IS NULL THEN
    NEW.exam_due_at := NEW.created_at + make_interval(
      days => (SELECT duration_days FROM stage_deadlines WHERE stage = 'PEMERIKSAAN'));
  END IF;
  RETURN NEW;
END; $$ LANGUAGE plpgsql;

CREATE TRIGGER trg_reports_stage_deadlines
  BEFORE INSERT ON reports
  FOR EACH ROW EXECUTE FUNCTION reports_set_stage_deadlines();

UPDATE reports SET
  review_due_at = COALESCE(review_due_at, created_at + make_interval(
    days => (SELECT duration_days FROM stage_deadlines WHERE stage = 'PENELAAHAN'))),
  exam_due_at = COALESCE(exam_due_at, created_at + make_interval(
    days => (SELECT duration_days FROM stage_deadlines WHERE stage = 'PEMERIKSAAN')))
WHERE status <> 'SELESAI'
  AND (review_due_at IS NULL OR exam_due_at IS NULL);
