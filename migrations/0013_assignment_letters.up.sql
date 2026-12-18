-- Surat Tugas penugasan Satgas.
--
-- Admin membuat surat tugas saat menugaskan kasus. Isi surat disimpan sebagai
-- data terstruktur (untuk ditampilkan/diaudit) dan PDF final (BYTEA) agar
-- dokumen yang diunduh/dikirim selalu sama dengan yang dipratinjau admin.
-- PDF berukuran ~100 KB sehingga aman disimpan di database dan ikut transaksi
-- penugasan (tidak ada berkas yatim di object storage bila transaksi gagal).

-- NIP petugas dipakai untuk mengisi tabel surat tugas. Kolom opsional karena
-- anggota Satgas mahasiswa tidak memiliki NIP.
ALTER TABLE users ADD COLUMN nip VARCHAR(30);

CREATE TABLE assignment_letters (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  case_id       BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  assignment_id BIGINT NOT NULL REFERENCES case_assignments(id) ON DELETE CASCADE,
  letter_number VARCHAR(100) NOT NULL,
  letter_date   DATE NOT NULL,
  city          VARCHAR(60) NOT NULL DEFAULT 'Bandung',
  chair_name    VARCHAR(100) NOT NULL,
  chair_nip     VARCHAR(30) NOT NULL,
  -- [{"user_id":1,"name":"...","nip":"...","description":"..."}]
  members       JSONB NOT NULL,
  pdf           BYTEA NOT NULL,
  created_by    BIGINT NOT NULL REFERENCES users(id),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT assignment_letters_number_key UNIQUE (letter_number)
);
CREATE INDEX idx_assignment_letters_case
  ON assignment_letters(case_id, created_at DESC);
