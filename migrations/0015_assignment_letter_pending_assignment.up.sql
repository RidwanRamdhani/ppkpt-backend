-- PJ baru ditetapkan setelah Surat Tugas ditandatangani.
--
-- Saat admin menyimpan penugasan bersurat, calon PJ, catatan, dan tenggat
-- disimpan pada surat (bukan di reports). Ketika PDF bertanda tangan
-- diunggah, penugasan diterapkan ke reports + case_assignments dan
-- assignment_id diisi. Surat lama (sebelum migrasi ini) memiliki assignee_id
-- NULL karena penugasannya sudah diterapkan.
ALTER TABLE assignment_letters
  ALTER COLUMN assignment_id DROP NOT NULL,
  ADD COLUMN assignee_id   BIGINT REFERENCES users(id),
  ADD COLUMN assign_note   TEXT,
  ADD COLUMN review_due_at TIMESTAMPTZ,
  ADD COLUMN exam_due_at   TIMESTAMPTZ;

-- Daftar "belum ditugaskan" mengecualikan kasus yang suratnya menunggu.
CREATE INDEX idx_assignment_letters_waiting_case
  ON assignment_letters(case_id) WHERE signed_at IS NULL AND assignee_id IS NOT NULL;
