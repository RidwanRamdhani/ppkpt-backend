-- Kebalikan migrasi 0009. Data timeline/tautan/saksi buatan Fase 2 hilang
-- (inheren); kronologi kasus baru tidak dapat dipulihkan (R12).

-- D. Saksi
DROP TABLE IF EXISTS report_witnesses;

-- C. Tautan bukti
DROP TABLE IF EXISTS report_evidence_links;

-- B. Timeline + kembalikan NOT NULL chronology
-- Laporan baru menyimpan NULL; isi string kosong agar NOT NULL dapat dipasang.
UPDATE reports SET chronology = '' WHERE chronology IS NULL;
ALTER TABLE reports ALTER COLUMN chronology SET NOT NULL;
DROP TABLE IF EXISTS report_timelines;

-- A. Kembalikan pivot ke tabel 0001 (reverse-map ID master -> kode lama).
INSERT INTO report_violation_types (report_id, violation_type_id)
SELECT rv.report_id, vt.id
FROM report_violations rv
JOIN violation_types vt ON vt.code = CASE rv.violation_id
         WHEN 'DISKRIMINASI' THEN 'DISKRIMINASI_INTOLERANSI'
         WHEN 'KEBIJAKAN'    THEN 'KEBIJAKAN_KEKERASAN'
         ELSE rv.violation_id
       END
ON CONFLICT DO NOTHING;

DROP TABLE IF EXISTS report_violations;
