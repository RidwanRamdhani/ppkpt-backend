package cases

import (
	"strings"
	"testing"
)

func validLetterInput() LetterInput {
	return LetterInput{
		LetterNumber: " 001/ST/PPKPT/XII/2026 ",
		LetterDate:   "2026-12-17",
		ChairName:    "  Dr.  Siti   Rahmawati ",
		ChairNIP:     "14780012",
		Members: []LetterMemberInput{
			{UserID: 7, NIP: " 1990 "},
			{UserID: 3, NIP: "1301"},
		},
	}
}

func TestValidateLetter_PJSelaluBarisPertama(t *testing.T) {
	fields := map[string]string{}
	got := validateLetter(validLetterInput(), 3, fields)
	if len(fields) != 0 {
		t.Fatalf("fields = %v", fields)
	}
	if got.chairName != "Dr. Siti Rahmawati" {
		t.Errorf("teks tidak dirapikan: %+v", got)
	}
	if got.date.Format("2006-01-02") != "2026-12-17" {
		t.Errorf("tanggal = %v", got.date)
	}
	if len(got.members) != 2 || got.members[0].UserID != 3 || got.members[0].NIP != "1301" ||
		got.members[1].UserID != 7 || got.members[1].NIP != "1990" {
		t.Errorf("urutan anggota = %+v", got.members)
	}
}

func TestValidateLetter_PJDitambahkanBilaTidakDipilih(t *testing.T) {
	in := validLetterInput()
	in.Members = nil
	fields := map[string]string{}
	got := validateLetter(in, 9, fields)
	if len(fields) != 0 || len(got.members) != 1 || got.members[0].UserID != 9 {
		t.Fatalf("members = %+v fields = %v", got.members, fields)
	}
}

func TestValidateLetter_FieldWajibDanFormat(t *testing.T) {
	// Nomor surat tidak lagi divalidasi dari form: diterbitkan sistem saat
	// simpan. Field lama yang tetap dikirim tidak menimbulkan galat.
	fields := map[string]string{}
	validateLetter(LetterInput{LetterNumber: "nomor bebas", LetterDate: "17-12-2026", ChairNIP: "12\n34"}, 1, fields)
	for _, key := range []string{"letter.chair_name", "letter.chair_nip", "letter.letter_date"} {
		if fields[key] == "" {
			t.Errorf("field %s seharusnya error; fields = %v", key, fields)
		}
	}
	if fields["letter.letter_number"] != "" {
		t.Errorf("letter_number seharusnya diabaikan; fields = %v", fields)
	}
}

func TestValidateLetter_AnggotaGandaDanBatas(t *testing.T) {
	in := validLetterInput()
	in.Members = append(in.Members, LetterMemberInput{UserID: 7})
	fields := map[string]string{}
	validateLetter(in, 3, fields)
	if !strings.Contains(fields["letter.members"], "lebih dari sekali") {
		t.Errorf("duplikat tidak ditolak: %v", fields)
	}

	in = validLetterInput()
	in.Members = nil
	for i := int64(1); i <= maxLetterMembers+1; i++ {
		in.Members = append(in.Members, LetterMemberInput{UserID: 100 + i})
	}
	fields = map[string]string{}
	validateLetter(in, 3, fields)
	if !strings.Contains(fields["letter.members"], "Maksimal") {
		t.Errorf("batas anggota tidak ditegakkan: %v", fields)
	}
}

func TestValidateLetter_NIPTerlaluPanjang(t *testing.T) {
	in := validLetterInput()
	in.Members[1].NIP = strings.Repeat("9", maxLetterNIPRunes+1)
	fields := map[string]string{}
	validateLetter(in, 3, fields)
	if fields["letter.members.1.nip"] == "" {
		t.Errorf("NIP panjang tidak ditolak: %v", fields)
	}
}

func TestValidateLetterRequest_TanpaSurat(t *testing.T) {
	_, err := validateLetterRequest(AssignInput{UserID: 1})
	if err == nil || !strings.Contains(err.Error(), "surat tugas") {
		t.Fatalf("err = %v", err)
	}
}
