-- R16 (14 Des 2026): kronologi tidak lagi menjadi input terpisah.
-- "Kejadian" (incidents) sudah memuat tanggal, lokasi, dan uraian sehingga
-- menjadi satu-satunya sumber urutan untuk BAP kronologis Fase 4 (#12).
-- Tabel report_timelines dari migrasi 0009 tidak terpakai dan dihapus.
-- Data uji hilang; tidak ada data produksi saat keputusan ini diambil.

DROP TABLE IF EXISTS report_timelines;

-- Indeks untuk membaca kejadian kasus secara kronologis (detail & BAP).
CREATE INDEX IF NOT EXISTS idx_incidents_report ON incidents(report_id, date_start);
