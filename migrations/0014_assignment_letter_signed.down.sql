DROP INDEX IF EXISTS idx_assignment_letters_unsigned;
ALTER TABLE assignment_letters
  DROP COLUMN IF EXISTS signed_uploaded_by,
  DROP COLUMN IF EXISTS signed_at,
  DROP COLUMN IF EXISTS signed_filename,
  DROP COLUMN IF EXISTS signed_pdf;
