package cases

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxLetterMembers      = 10
	maxLetterNumberRunes  = 100
	maxLetterPersonRunes  = 100
	maxLetterNIPRunes     = 30
	letterFieldPrefix     = "letter."
	letterMembersField    = letterFieldPrefix + "members"
	letterValidationTitle = "Data surat tugas belum lengkap atau tidak valid."
)

// LetterInput adalah isi surat tugas yang diisi admin pada form penugasan.
//
// Nomor laporan, nama petugas, dan kota diambil dari data sistem; admin hanya
// mengisi data yang tidak tersimpan di sistem (nomor & tanggal surat, Ketua
// Satgas penanda tangan, anggota tim tambahan, serta NIP).
type LetterInput struct {
	LetterNumber string              `json:"letter_number"`
	LetterDate   string              `json:"letter_date"`
	ChairName    string              `json:"chair_name"`
	ChairNIP     string              `json:"chair_nip"`
	Members      []LetterMemberInput `json:"members"`
}

// LetterMemberInput adalah satu petugas pada tabel surat tugas. NIP kosong
// berarti memakai NIP yang tersimpan pada akun (bila ada).
type LetterMemberInput struct {
	UserID int64  `json:"user_id"`
	NIP    string `json:"nip"`
}

// validLetter adalah LetterInput yang sudah dirapikan dan divalidasi.
type validLetter struct {
	number    string
	date      time.Time
	chairName string
	chairNIP  string
	// members selalu diawali penanggung jawab kasus dan bebas duplikat.
	members []LetterMemberInput
}

// validateLetter memeriksa isi surat tugas dan menulis pesan per field ke
// fields (kunci diawali "letter."). leadID adalah penanggung jawab kasus yang
// selalu dicantumkan pada baris pertama tabel.
func validateLetter(in LetterInput, leadID int64, fields map[string]string) validLetter {
	out := validLetter{
		number:    strings.TrimSpace(in.LetterNumber),
		chairName: collapseSpaces(in.ChairName),
		chairNIP:  strings.TrimSpace(in.ChairNIP),
	}

	checkText(out.number, "letter_number", "Nomor surat", maxLetterNumberRunes, true, fields)
	checkText(out.chairName, "chair_name", "Nama Ketua Satgas", maxLetterPersonRunes, true, fields)
	checkText(out.chairNIP, "chair_nip", "NIP Ketua Satgas", maxLetterNIPRunes, true, fields)

	rawDate := strings.TrimSpace(in.LetterDate)
	if rawDate == "" {
		fields[letterFieldPrefix+"letter_date"] = "Tanggal surat wajib diisi."
	} else if parsed, err := time.Parse(dueDateLayout, rawDate); err != nil {
		fields[letterFieldPrefix+"letter_date"] = "Tanggal surat tidak valid (YYYY-MM-DD)."
	} else {
		out.date = parsed
	}

	// Penanggung jawab selalu menjadi baris pertama. Bila admin tidak
	// mencantumkannya, baris PJ ditambahkan otomatis.
	seen := make(map[int64]bool, len(in.Members)+1)
	lead := LetterMemberInput{UserID: leadID}
	others := make([]LetterMemberInput, 0, len(in.Members))
	for i, member := range in.Members {
		member.NIP = strings.TrimSpace(member.NIP)
		if member.UserID <= 0 {
			fields[letterMembersField] = "Anggota tim tidak valid."
			continue
		}
		if seen[member.UserID] {
			fields[letterMembersField] = "Anggota tim tidak boleh dipilih lebih dari sekali."
			continue
		}
		seen[member.UserID] = true
		checkText(member.NIP, fmt.Sprintf("members.%d.nip", i), "NIP/NIM", maxLetterNIPRunes, false, fields)
		if member.UserID == leadID {
			lead.NIP = member.NIP
			continue
		}
		others = append(others, member)
	}
	out.members = append([]LetterMemberInput{lead}, others...)
	if len(out.members) > maxLetterMembers {
		fields[letterMembersField] = fmt.Sprintf("Maksimal %d petugas dalam satu surat tugas.", maxLetterMembers)
	}
	return out
}

// checkText memvalidasi teks satu baris: wajib (opsional), panjang maksimal,
// dan tanpa karakter kontrol agar aman dicetak ke PDF.
func checkText(value, field, label string, maxRunes int, required bool, fields map[string]string) {
	key := letterFieldPrefix + field
	switch {
	case value == "" && required:
		fields[key] = label + " wajib diisi."
	case utf8.RuneCountInString(value) > maxRunes:
		fields[key] = fmt.Sprintf("%s maksimal %d karakter.", label, maxRunes)
	case strings.IndexFunc(value, unicode.IsControl) >= 0:
		fields[key] = label + " mengandung karakter yang tidak diizinkan."
	}
}

// collapseSpaces merapikan spasi ganda pada nama.
func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
