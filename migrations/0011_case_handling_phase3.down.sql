-- Kebalikan migrasi 0011_case_handling_phase3.

-- D. Analisis per terlapor.
DROP TABLE IF EXISTS case_analysis_followups;
DROP TABLE IF EXISTS case_analysis_factors;
DROP TABLE IF EXISTS case_analyses;

-- C. Rekomendasi dari master followups.
-- Baris berbentuk followup master belum dapat memenuhi NOT NULL lama; hapus
-- sebelum mengembalikan constraint (rollback mengembalikan bentuk pra-Fase 3).
DELETE FROM recommendations WHERE category IS NULL OR severity IS NULL;
ALTER TABLE recommendations
  DROP CONSTRAINT IF EXISTS recommendations_source_check,
  DROP COLUMN IF EXISTS followup_id,
  ALTER COLUMN category SET NOT NULL,
  ALTER COLUMN severity SET NOT NULL;

-- B. Tipe pihak diperiksa + tautan saksi.
ALTER TABLE parties
  DROP CONSTRAINT IF EXISTS parties_witness_id_unique,
  DROP COLUMN IF EXISTS witness_id;
ALTER TABLE session_participants
  DROP CONSTRAINT IF EXISTS session_participants_exam_type_check,
  DROP COLUMN IF EXISTS exam_type;

-- A. Hasil penelaahan.
ALTER TABLE review_notes
  DROP CONSTRAINT IF EXISTS review_notes_result_check,
  DROP COLUMN IF EXISTS result;
