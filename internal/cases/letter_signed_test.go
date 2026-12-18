package cases

import (
	"strings"
	"testing"
)

func TestValidateSignedPDF(t *testing.T) {
	cases := map[string]struct {
		pdf  []byte
		want string
	}{
		"kosong":        {nil, "Pilih berkas"},
		"bukan pdf":     {[]byte("PK\x03\x04 docx"), "format PDF"},
		"terlalu besar": {append([]byte("%PDF-"), make([]byte, MaxSignedLetterBytes)...), "10 MB"},
		"valid":         {[]byte("%PDF-1.7 isi"), ""},
	}
	for name, tc := range cases {
		err := validateSignedPDF(tc.pdf)
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: err = %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, ingin memuat %q", name, err, tc.want)
		}
	}
}
