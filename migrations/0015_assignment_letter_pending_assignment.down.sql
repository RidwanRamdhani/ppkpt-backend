DROP INDEX IF EXISTS idx_assignment_letters_waiting_case;
-- Surat yang belum diterapkan tidak memiliki assignment_id; hapus sebelum
-- mengembalikan NOT NULL.
DELETE FROM assignment_letters WHERE assignment_id IS NULL;
ALTER TABLE assignment_letters
  DROP COLUMN IF EXISTS exam_due_at,
  DROP COLUMN IF EXISTS review_due_at,
  DROP COLUMN IF EXISTS assign_note,
  DROP COLUMN IF EXISTS assignee_id,
  ALTER COLUMN assignment_id SET NOT NULL;
