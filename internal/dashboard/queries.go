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
