package dashboard

// Kueri agregat dashboard (M08). Semua dimensi memakai COUNT(DISTINCT report_id)
// bila satu kasus dapat memiliki banyak nilai (jenis dugaan, pihak), sehingga
// jumlah antar kategori boleh melebihi total kasus. Tidak ada kolom identitas
// kasus/pihak yang diambil, sesuai FR-45.

// totalCasesSQL menghitung seluruh kasus yang dibuat pada rentang periode.
const totalCasesSQL = `
SELECT count(*)
FROM reports
WHERE created_at >= $1 AND created_at < $2`

// statusCountsSQL menghitung kasus per status pada rentang periode.
const statusCountsSQL = `
SELECT status, count(*)
FROM reports
WHERE created_at >= $1 AND created_at < $2
GROUP BY status`

// monthlyTrendSQL menghitung kasus per bulan pada rentang periode. Bulan
// dihitung dalam WIB agar konsisten dengan batas periode.
const monthlyTrendSQL = `
SELECT to_char(date_trunc('month', created_at AT TIME ZONE 'Asia/Jakarta'), 'YYYY-MM') AS month,
       count(*)
FROM reports
WHERE created_at >= $1 AND created_at < $2
GROUP BY 1
ORDER BY 1`

// violationDistributionSQL menghitung kasus per jenis dugaan kekerasan.
const violationDistributionSQL = `
SELECT vt.code, count(DISTINCT r.id)
FROM reports r
JOIN report_violation_types rvt ON rvt.report_id = r.id
JOIN violation_types vt ON vt.id = rvt.violation_type_id
WHERE r.created_at >= $1 AND r.created_at < $2
GROUP BY vt.code
ORDER BY count(DISTINCT r.id) DESC, vt.code`

// channelDistributionSQL menghitung kasus per kanal pelaporan.
const channelDistributionSQL = `
SELECT channel, count(*)
FROM reports
WHERE created_at >= $1 AND created_at < $2
GROUP BY channel
ORDER BY count(*) DESC, channel`

// facultyDistributionSQL menghitung kasus per fakultas/unit korban (D35).
// Kasus tanpa fakultas korban dikelompokkan sebagai TIDAK_DIKETAHUI.
const facultyDistributionSQL = `
SELECT COALESCE(NULLIF(p.faculty, ''), 'TIDAK_DIKETAHUI') AS label,
       count(DISTINCT r.id)
FROM reports r
JOIN parties p ON p.report_id = r.id AND p.party_type = 'KORBAN'
WHERE r.created_at >= $1 AND r.created_at < $2
GROUP BY 1
ORDER BY count(DISTINCT r.id) DESC, 1`

// reportedCategoryDistributionSQL menghitung kasus per kategori terlapor.
const reportedCategoryDistributionSQL = `
SELECT COALESCE(NULLIF(p.category, ''), 'TIDAK_DIKETAHUI') AS label,
       count(DISTINCT r.id)
FROM reports r
JOIN parties p ON p.report_id = r.id AND p.party_type = 'TERLAPOR'
WHERE r.created_at >= $1 AND r.created_at < $2
GROUP BY 1
ORDER BY count(DISTINCT r.id) DESC, 1`

// sanctionSeverityDistributionSQL menghitung kasus per tingkat rekomendasi
// sanksi. Hanya kesimpulan yang sudah diajukan (DIAJUKAN) yang dihitung agar
// draf yang masih dapat berubah tidak memengaruhi angka dashboard.
const sanctionSeverityDistributionSQL = `
SELECT rc.severity, count(DISTINCT r.id)
FROM reports r
JOIN conclusions c ON c.report_id = r.id
JOIN recommendations rc ON rc.conclusion_id = c.id
WHERE r.created_at >= $1 AND r.created_at < $2
  AND c.submission_status = 'DIAJUKAN'
GROUP BY rc.severity
ORDER BY count(DISTINCT r.id) DESC, rc.severity`

// officerWorkloadSQL menghitung kasus aktif (belum SELESAI) yang ditangani
// setiap anggota Satgas. Ini kondisi saat ini, bukan agregat per periode.
const officerWorkloadSQL = `
SELECT u.id, u.name, count(r.id)
FROM users u
LEFT JOIN reports r ON r.assigned_to = u.id AND r.status <> 'SELESAI'
WHERE u.role = 'SATGAS' AND u.is_active
GROUP BY u.id, u.name
ORDER BY count(r.id) DESC, u.name`

// ownWorkloadSQL menghitung kasus aktif yang ditangani pemanggil.
const ownWorkloadSQL = `
SELECT count(*)
FROM reports
WHERE assigned_to = $1 AND status <> 'SELESAI'`

// deadlineSummarySQL menghitung kasus terbuka yang mendekati atau melewati
// tenggat (FR-44). Perbandingan memakai tanggal kalender WIB agar konsisten
// dengan deadline.Evaluate: tenggat yang jatuh hari ini masih "mendekati",
// bukan "melewati". Indikator bersifat kondisi saat ini, bukan per periode.
const deadlineSummarySQL = `
SELECT
  count(*) FILTER (
    WHERE status = 'PENELAAHAN' AND review_due_at IS NOT NULL
      AND (review_due_at AT TIME ZONE 'Asia/Jakarta')::date
          < (now() AT TIME ZONE 'Asia/Jakarta')::date
  ) AS review_overdue,
  count(*) FILTER (
    WHERE status = 'PENELAAHAN' AND review_due_at IS NOT NULL
      AND (review_due_at AT TIME ZONE 'Asia/Jakarta')::date
          >= (now() AT TIME ZONE 'Asia/Jakarta')::date
      AND (review_due_at AT TIME ZONE 'Asia/Jakarta')::date
          <= (now() AT TIME ZONE 'Asia/Jakarta')::date + ($1::int)
  ) AS review_approaching,
  count(*) FILTER (
    WHERE status = 'PEMERIKSAAN' AND exam_due_at IS NOT NULL
      AND (exam_due_at AT TIME ZONE 'Asia/Jakarta')::date
          < (now() AT TIME ZONE 'Asia/Jakarta')::date
  ) AS exam_overdue,
  count(*) FILTER (
    WHERE status = 'PEMERIKSAAN' AND exam_due_at IS NOT NULL
      AND (exam_due_at AT TIME ZONE 'Asia/Jakarta')::date
          >= (now() AT TIME ZONE 'Asia/Jakarta')::date
      AND (exam_due_at AT TIME ZONE 'Asia/Jakarta')::date
          <= (now() AT TIME ZONE 'Asia/Jakarta')::date + ($2::int)
  ) AS exam_approaching
FROM reports
WHERE status IN ('PENELAAHAN','PEMERIKSAAN')`

// stageDurationSQL menghitung rata-rata lama tiap tahap (hari) dari
// status_history untuk kasus yang dibuat pada periode terpilih. Durasi tahap =
// jarak ke transisi berikutnya; tahap terakhir yang belum berpindah tidak
// dihitung.
const stageDurationSQL = `
SELECT t.to_status,
       round((avg(EXTRACT(EPOCH FROM (t.next_at - t.changed_at))) / 86400)::numeric, 2)::double precision
FROM (
  SELECT sh.report_id, sh.to_status, sh.changed_at,
         lead(sh.changed_at) OVER (PARTITION BY sh.report_id ORDER BY sh.changed_at, sh.id) AS next_at
  FROM status_history sh
  JOIN reports r ON r.id = sh.report_id
  WHERE r.created_at >= $1 AND r.created_at < $2
) t
WHERE t.next_at IS NOT NULL
GROUP BY t.to_status`
