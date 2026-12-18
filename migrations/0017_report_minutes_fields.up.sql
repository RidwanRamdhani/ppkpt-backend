-- Isian opsional pada form pelaporan untuk melengkapi Berita Acara
-- Pengaduan (BAP): tempat/tanggal lahir setiap pihak, hubungan pelapor dengan
-- korban (bila pelapor bukan korban), dan waktu (jam) setiap kejadian.
-- Seluruhnya opsional sehingga laporan lama tetap valid.
ALTER TABLE reporters
  ADD COLUMN birth_info         VARCHAR(100),
  ADD COLUMN relation_to_victim VARCHAR(100);

ALTER TABLE parties
  ADD COLUMN birth_info VARCHAR(100);

ALTER TABLE incidents
  ADD COLUMN time_info VARCHAR(50);
