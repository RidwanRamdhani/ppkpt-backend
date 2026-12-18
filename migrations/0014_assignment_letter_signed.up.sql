-- Surat Tugas harus ditandatangani Ketua Satgas sebelum dikirim ke petugas.
--
-- Saat penugasan disimpan, surat berstatus draf (pdf = hasil generate sistem).
-- Admin mengunduh draf, meminta tanda tangan, lalu mengunggah hasil scan/PDF
-- bertanda tangan. Baru pada saat itu surat dikirim ke Satgas.
-- Status diturunkan dari signed_at: NULL = menunggu tanda tangan.
ALTER TABLE assignment_letters
  ADD COLUMN signed_pdf         BYTEA,
  ADD COLUMN signed_filename    VARCHAR(255),
  ADD COLUMN signed_at          TIMESTAMPTZ,
  ADD COLUMN signed_uploaded_by BIGINT REFERENCES users(id);

-- Daftar "menunggu tanda tangan" di halaman admin.
CREATE INDEX idx_assignment_letters_unsigned
  ON assignment_letters(created_at DESC) WHERE signed_at IS NULL;
