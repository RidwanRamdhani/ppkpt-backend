-- SEC-19: penandaan kemungkinan laporan duplikat.
-- content_fingerprint = SHA-256 kanonik isi laporan yang dihitung aplikasi saat
-- submit. possible_duplicate_of = laporan lain dengan fingerprint sama dalam
-- jendela waktu deteksi (default 72 jam). Penandaan bersifat informatif untuk
-- ditelaah PJ; laporan tetap disimpan dan pelapor tetap menerima tiket baru.

ALTER TABLE reports
  ADD COLUMN content_fingerprint CHAR(64),
  ADD COLUMN possible_duplicate_of BIGINT REFERENCES reports(id) ON DELETE SET NULL;

CREATE INDEX idx_reports_fingerprint
  ON reports (content_fingerprint, created_at)
  WHERE content_fingerprint IS NOT NULL;
