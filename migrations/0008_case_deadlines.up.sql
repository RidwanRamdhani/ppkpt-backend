-- Revisi lanjutan: tenggat diatur per kasus oleh admin saat menugaskan, bukan
-- lagi durasi global per tahap.
--
-- Trigger default dihapus agar kasus baru tidak lagi menerima tenggat otomatis.
-- Nilai review_due_at/exam_due_at yang sudah tersimpan pada kasus lama
-- dipertahankan sebagai snapshot.

DROP TRIGGER IF EXISTS trg_reports_stage_deadlines ON reports;
DROP FUNCTION IF EXISTS reports_set_stage_deadlines();
DROP TABLE IF EXISTS stage_deadlines;
