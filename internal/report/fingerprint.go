package report

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
)

// Fingerprint menghitung SHA-256 kanonik dari isi laporan yang stabil terhadap
// pengiriman ulang tidak sengaja (mis. dobel-klik atau kirim ulang karena
// ragu). Field yang ikut di-hash: identitas pelapor (nama, email, telepon,
// NIM/NIK), korban bila pelapor bukan korban, tiap terlapor, tiap kejadian
// (tanggal mulai, lokasi, deskripsi), jenis dugaan (diurutkan), URL tautan
// bukti (diurutkan), dan deskripsi tambahan.
//
// Field yang bervariasi antar pengiriman wajar (cap waktu, versi persetujuan,
// nama berkas bukti) tidak disertakan agar tidak memecah deteksi duplikat.
// Teks dinormalkan (huruf kecil, trim, spasi beruntun diringkas) sehingga
// perbedaan kapitalisasi/spasi tidak mengubah fingerprint.
func Fingerprint(sub Submission) string {
	var b strings.Builder

	part := func(label string, values ...string) {
		writeFingerprintPart(&b, label)
		for _, v := range values {
			writeFingerprintPart(&b, normalizeFingerprintText(v))
		}
	}

	r := sub.Reporter
	part("reporter", r.Name, r.Email, r.Phone, r.IDNumber)
	part("reporter_is_victim", strconv.FormatBool(sub.ReporterIsVictim))

	if !sub.ReporterIsVictim && sub.Victim != nil {
		part("victim", sub.Victim.Name)
	} else {
		part("victim")
	}

	for _, accused := range sub.Accused {
		part("accused",
			accused.Name,
			accused.Gender,
			accused.Category,
			accused.IDNumber,
			accused.Institution,
			accused.Contact,
		)
	}

	for _, inc := range sub.Incidents {
		part("incident",
			inc.DateStart.Format("2006-01-02"),
			inc.Location,
			inc.Description,
		)
	}

	violations := append([]string(nil), sub.ViolationTypes...)
	sort.Strings(violations)
	for _, code := range violations {
		part("violation", code)
	}

	links := make([]string, 0, len(sub.EvidenceLinks))
	for _, l := range sub.EvidenceLinks {
		links = append(links, normalizeFingerprintText(l.URL))
	}
	sort.Strings(links)
	for _, u := range links {
		part("evidence_link", u)
	}

	part("additional_description", sub.AdditionalDescription)

	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// writeFingerprintPart menulis satu nilai dengan penanda panjang sehingga
// kombinasi nilai berbeda tidak dapat menghasilkan string kanonik yang sama.
func writeFingerprintPart(b *strings.Builder, value string) {
	b.WriteString(strconv.Itoa(len(value)))
	b.WriteByte(':')
	b.WriteString(value)
	b.WriteByte('|')
}

// normalizeFingerprintText menyeragamkan teks bebas: huruf kecil, trim, dan
// spasi beruntun diringkas menjadi satu spasi.
func normalizeFingerprintText(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}
