-- Isian terakhir Berita Acara Pengaduan per kasus.
--
-- Sebagian data berita acara tidak tersimpan di data kasus (mis. tempat/
-- tanggal lahir, nomor WA terlapor, hubungan dengan terlapor) dan dilengkapi
-- Satgas di form. Isian terakhir disimpan agar berita acara berikutnya tidak
-- perlu diketik ulang. PDF-nya sendiri tetap tersimpan sebagai berkas BAI.
CREATE TABLE case_minutes_drafts (
  report_id  BIGINT PRIMARY KEY REFERENCES reports(id) ON DELETE CASCADE,
  data       JSONB NOT NULL,
  updated_by BIGINT NOT NULL REFERENCES users(id),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
