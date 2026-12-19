-- Penomoran otomatis Surat Tugas dan Berita Acara Pengaduan.
--
-- Nomor dikelola sistem per jenis dan tahun (WIB):
--   NNN/ST/PPKPT/BULAN-ROMAWI/TAHUN  dan  NNN/BAP/PPKPT/BULAN-ROMAWI/TAHUN
-- Nomor terbit saat dokumen disimpan (di dalam transaksi yang sama), tidak
-- pernah dipakai ulang bila dokumen batal, dan tidak dapat dikoreksi.

CREATE TABLE letter_sequences (
  kind       TEXT NOT NULL,
  period     INTEGER NOT NULL,
  last_value INTEGER NOT NULL CHECK (last_value > 0),
  PRIMARY KEY (kind, period)
);

-- Registry nomor Berita Acara yang sudah terbit. Setiap simpan berita acara
-- menerbitkan nomor baru, sehingga satu kasus dapat memiliki beberapa nomor.
CREATE TABLE bap_letters (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  report_id     BIGINT NOT NULL REFERENCES reports(id) ON DELETE CASCADE,
  evidence_id   BIGINT NOT NULL REFERENCES evidences(id) ON DELETE CASCADE,
  letter_number VARCHAR(100) NOT NULL,
  issued_by     BIGINT NOT NULL REFERENCES users(id),
  issued_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  CONSTRAINT bap_letters_number_key UNIQUE (letter_number)
);
CREATE INDEX idx_bap_letters_report ON bap_letters(report_id, issued_at DESC);

-- Baseline dari nomor manual yang sudah ada: nomor otomatis berikutnya adalah
-- max + 1 agar tidak bentrok dengan nomor yang pernah dipakai (format berawalan
-- angka urut dan berakhiran tahun empat digit; nomor lain diabaikan).
INSERT INTO letter_sequences (kind, period, last_value)
SELECT kind, period, max(seq)
FROM (
  SELECT 'ST' AS kind,
         substring(letter_number FROM '([0-9]{4})$')::int AS period,
         substring(letter_number FROM '^([0-9]+)')::int AS seq
  FROM assignment_letters
  UNION ALL
  SELECT 'BAP' AS kind,
         substring(data->>'number' FROM '([0-9]{4})$')::int AS period,
         substring(data->>'number' FROM '^([0-9]+)')::int AS seq
  FROM case_minutes_drafts
) existing
WHERE period IS NOT NULL AND seq IS NOT NULL
GROUP BY kind, period;
