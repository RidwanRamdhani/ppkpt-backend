-- Fase 1 revisi (#16): konfigurasi tenggat per tahap.
-- Keputusan R6: admin menentukan durasi (jumlah hari); perhitungan hari
-- kalender saja (tanpa day_type).
-- Keputusan R7: tenggat dihitung dan disimpan SEKALI saat kasus dibuat, bukan
-- saat memasuki tahap. Perubahan config otomatis hanya berlaku untuk kasus baru.
--
-- Ambang peringatan (#D7) tidak termasuk konfigurasi ini; nilainya tetap
-- seperti sebelumnya.

CREATE TABLE stage_deadlines (
  stage         VARCHAR(30) PRIMARY KEY,
  duration_days INT NOT NULL CHECK (duration_days BETWEEN 1 AND 365),
  updated_by    BIGINT REFERENCES users(id),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Nilai awal = perilaku sebelum revisi (7 dan 30 hari kalender).
INSERT INTO stage_deadlines (stage, duration_days) VALUES
  ('PENELAAHAN', 7),
  ('PEMERIKSAAN', 30);

-- Tenggat diisi otomatis saat baris laporan dibuat, termasuk dari kanal portal
-- dan input manual. BEFORE INSERT melihat default created_at (now()).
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

-- Backfill kasus lama yang belum tertutup agar tetap punya tenggat. Kasus lama
-- yang tenggatnya sudah terisi tidak diubah (snapshot dipertahankan).
UPDATE reports SET
  review_due_at = COALESCE(review_due_at, created_at + make_interval(
    days => (SELECT duration_days FROM stage_deadlines WHERE stage = 'PENELAAHAN'))),
  exam_due_at = COALESCE(exam_due_at, created_at + make_interval(
    days => (SELECT duration_days FROM stage_deadlines WHERE stage = 'PEMERIKSAAN')))
WHERE status <> 'SELESAI'
  AND (review_due_at IS NULL OR exam_due_at IS NULL);
