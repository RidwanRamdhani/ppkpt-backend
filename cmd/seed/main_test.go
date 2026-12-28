package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

type fakeCreator struct {
	existing map[string]bool
	fail     map[string]error
	created  []auth.CreateUserInput
}

func (f *fakeCreator) CreateUser(_ context.Context, in auth.CreateUserInput) (*auth.User, error) {
	if err := f.fail[in.Username]; err != nil {
		return nil, err
	}
	if f.existing[in.Username] {
		return nil, auth.ErrUserExists
	}
	f.created = append(f.created, in)
	return &auth.User{Username: in.Username, Email: in.Email, Role: in.Role}, nil
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestPlan_TanpaEnvDanTanpaDemo(t *testing.T) {
	a, demoPW, err := plan(env(nil), false)
	if err != nil || len(a) != 0 {
		t.Fatalf("plan kosong = %v, %v", a, err)
	}
	if demoPW != "" {
		t.Fatalf("password demo harus kosong tanpa -demo, dapat %q", demoPW)
	}
	var out, errb bytes.Buffer
	if _, code := seed(context.Background(), &fakeCreator{}, a, &out, &errb); code != exitOK || !strings.Contains(out.String(), "Tidak ada akun") {
		t.Fatalf("seed kosong: %d %s", code, out.String())
	}
}

func TestPlan_AkunAwalDariEnv(t *testing.T) {
	a, demoPW, err := plan(env(map[string]string{ //nolint:gosec // kredensial akun uji
		"SEED_SATGAS_USERNAME": "satgas.utama", "SEED_SATGAS_EMAIL": "satgas@kampus.ac.id", "SEED_SATGAS_NAME": "Ketua",
		"SEED_PEJABAT_USERNAME": "rektor", "SEED_PEJABAT_EMAIL": "rektor@kampus.ac.id", "SEED_PEJABAT_PASSWORD": "Sandi-Rektor-123",
		"SEED_DEMO_PASSWORD": "tidak-dipakai-tanpa-demo",
	}), false)
	if err != nil || len(a) != 2 {
		t.Fatalf("plan = %v, %v", a, err)
	}
	if demoPW != "" {
		t.Fatalf("password demo harus kosong tanpa -demo, dapat %q", demoPW)
	}
	s, p := a[0], a[1]
	if s.in.Role != auth.RoleSatgas || s.in.Name != "Ketua" || !s.generated || auth.ValidatePassword(s.in.Password) != nil || !s.in.MustChangePassword {
		t.Fatalf("satgas: %+v", s)
	}
	if p.in.Role != auth.RolePejabat || p.generated || p.in.Password != "Sandi-Rektor-123" || p.in.Name != "Pejabat Berwenang" {
		t.Fatalf("pejabat: %+v", p)
	}

	// Grup tanpa email dilewati.
	a, _, _ = plan(env(map[string]string{"SEED_SATGAS_USERNAME": "x"}), false)
	if len(a) != 0 {
		t.Fatal("grup tanpa email harus dilewati")
	}
}

func TestPlan_Demo(t *testing.T) {
	a, demoPW, err := plan(env(nil), true)
	if err != nil || len(a) != 5 {
		t.Fatalf("plan demo = %d, %v", len(a), err)
	}
	if demoPW == "" {
		t.Fatal("SEED_DEMO_PASSWORD kosong harus menghasilkan password acak yang dilaporkan")
	}
	if auth.ValidatePassword(demoPW) != nil {
		t.Fatal("password demo acak harus lolos kebijakan agar akun demo bisa dibuat")
	}
	for _, x := range a {
		if x.in.MustChangePassword || x.in.Password != demoPW || !strings.HasSuffix(x.in.Email, "@demo.ppkpt.local") || x.generated {
			t.Fatalf("akun demo salah: %+v", x)
		}
	}
	// Password demo dari env dipakai apa adanya dan tidak dilaporkan sebagai acak.
	a, demoPW, _ = plan(env(map[string]string{"SEED_DEMO_PASSWORD": "Demo-Lain-2026"}), true) //nolint:gosec // kredensial uji
	if a[0].in.Password != "Demo-Lain-2026" || demoPW != "" {
		t.Fatal("SEED_DEMO_PASSWORD tidak dipakai / tetap dilaporkan sebagai acak")
	}
	// Dua pemanggilan tanpa env harus menghasilkan password berbeda (acak, bukan konstanta).
	_, pw1, _ := plan(env(nil), true)
	_, pw2, _ := plan(env(nil), true)
	if pw1 == "" || pw2 == "" || pw1 == pw2 {
		t.Fatalf("password demo harus acak per pemanggilan: %q vs %q", pw1, pw2)
	}
}

func TestSeed_IdempotenDanMelaporkanGalat(t *testing.T) {
	accts, _, _ := plan(env(nil), true)
	valErr := httpx.ErrValidation("Data akun tidak valid.")
	valErr.Fields = map[string]string{"password": "lemah"}
	f := &fakeCreator{existing: map[string]bool{"satgas.a": true}, fail: map[string]error{"satgas.c": valErr}}
	var out, errb bytes.Buffer

	created, code := seed(context.Background(), f, accts, &out, &errb)
	if code != exitFailure {
		t.Fatalf("exit %d, mau %d karena satu akun gagal", code, exitFailure)
	}
	if len(created) != 3 {
		t.Fatalf("dibuat (dilaporkan seed) %d akun, mau 3", len(created))
	}
	if !strings.Contains(out.String(), "Dilewati (sudah ada): satgas.a") {
		t.Fatalf("akun yang ada harus dilewati: %s", out.String())
	}
	if len(f.created) != 3 { // satgas.b, pejabat.a, dan admin.a tetap dibuat walau satgas.c gagal
		t.Fatalf("dibuat %d akun, mau 3", len(f.created))
	}
	if !strings.Contains(errb.String(), "password: lemah") {
		t.Fatalf("detail field harus tampil: %s", errb.String())
	}

	// Dijalankan ulang tanpa galat buatan: semua sudah ada -> sukses, tanpa
	// akun baru yang dibuat.
	f2 := &fakeCreator{existing: map[string]bool{"satgas.a": true, "satgas.b": true, "satgas.c": true, "pejabat.a": true, "admin.a": true}}
	out.Reset()
	created, code = seed(context.Background(), f2, accts, &out, &errb)
	if code != exitOK || strings.Count(out.String(), "Dilewati") != 5 {
		t.Fatalf("seed ulang: %d %s", code, out.String())
	}
	if len(created) != 0 {
		t.Fatalf("seed ulang tidak boleh melaporkan akun dibuat: %d", len(created))
	}
}

func TestSeed_PasswordAcakHanyaDicetakBilaDibuat(t *testing.T) {
	accts, _, _ := plan(env(map[string]string{"SEED_SATGAS_USERNAME": "satgas.utama", "SEED_SATGAS_EMAIL": "s@kampus.ac.id"}), false)
	var out, errb bytes.Buffer
	seed(context.Background(), &fakeCreator{}, accts, &out, &errb)
	if !strings.Contains(out.String(), accts[0].in.Password) {
		t.Fatal("password acak harus dicetak saat akun dibuat")
	}
	out.Reset()
	seed(context.Background(), &fakeCreator{existing: map[string]bool{"satgas.utama": true}}, accts, &out, &errb)
	if strings.Contains(out.String(), accts[0].in.Password) {
		t.Fatal("password tidak boleh dicetak bila akun dilewati")
	}
}
