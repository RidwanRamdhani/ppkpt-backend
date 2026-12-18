package mailer

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"strings"
	"testing"
	"time"
)

func newTestMailer(t *testing.T) *Mailer {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m, err := New(Config{
		Host: "localhost",
		Port: 1025,
		From: "noreply@ppkpt.local",
	}, logger)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return m
}

func TestNew_MenolakFromTidakValid(t *testing.T) {
	if _, err := New(Config{Host: "localhost", From: "bukan email"}, nil); err == nil {
		t.Fatal("SMTP_FROM tidak valid harus ditolak")
	}
}

func TestCompose_MenyusunHeaderDanMencegahInjeksi(t *testing.T) {
	m := newTestMailer(t)
	msg, err := m.compose("penerima@example.test", "Status\r\nBcc: evil@example.test", "Halo\nDunia", nil)
	if err != nil {
		t.Fatalf("compose: %v", err)
	}

	data := string(msg.data)
	if !strings.Contains(data, "To: <penerima@example.test>") {
		t.Errorf("header To tidak ada: %q", data)
	}
	if strings.Contains(data, "\r\nBcc:") {
		t.Errorf("injeksi header lolos: %q", data)
	}
	if !strings.Contains(data, "Subject: Status Bcc: evil@example.test") {
		t.Errorf("subject tidak disanitasi: %q", data)
	}
	if !strings.Contains(data, "Halo\r\nDunia") {
		t.Errorf("body tidak memakai CRLF: %q", data)
	}
	if msg.to != "penerima@example.test" {
		t.Errorf("alamat amplop = %q", msg.to)
	}
}

func TestCompose_MenolakAlamatPenerimaTidakValid(t *testing.T) {
	m := newTestMailer(t)
	if _, err := m.compose("bukan-email", "Subjek", "Body", nil); err == nil {
		t.Fatal("alamat penerima tidak valid harus ditolak")
	}
}

func TestSend_MemasukkanKeAntrean(t *testing.T) {
	m := newTestMailer(t)
	m.Send("penerima@example.test", "Subjek", "Body")

	select {
	case msg := <-m.queue:
		if msg.to != "penerima@example.test" {
			t.Fatalf("alamat = %q", msg.to)
		}
	case <-time.After(time.Second):
		t.Fatal("email tidak masuk antrean")
	}
}

func TestDeliverWithRetry_BerhasilSetelahDuaKegagalan(t *testing.T) {
	m := newTestMailer(t)
	m.retryDelays = []time.Duration{time.Millisecond, time.Millisecond}

	attempts := 0
	m.send = func(context.Context, outgoing) error {
		attempts++
		if attempts < 3 {
			return errors.New("smtp sibuk")
		}
		return nil
	}

	m.deliverWithRetry(context.Background(), outgoing{to: "a@b.test"})
	if attempts != 3 {
		t.Fatalf("percobaan = %d, mau 3", attempts)
	}
}

func TestDeliverWithRetry_BerhentiSetelahBatasPercobaan(t *testing.T) {
	m := newTestMailer(t)
	m.retryDelays = []time.Duration{time.Millisecond, time.Millisecond}

	attempts := 0
	m.send = func(context.Context, outgoing) error {
		attempts++
		return errors.New("smtp mati")
	}

	m.deliverWithRetry(context.Background(), outgoing{to: "a@b.test"})
	if attempts != 3 {
		t.Fatalf("percobaan = %d, mau 3 (1 kirim + 2 retry)", attempts)
	}
}

func TestDeliverWithRetry_BerhentiSaatContextDibatalkan(t *testing.T) {
	m := newTestMailer(t)
	m.retryDelays = []time.Duration{time.Hour}

	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	m.send = func(context.Context, outgoing) error {
		attempts++
		cancel()
		return errors.New("gagal")
	}

	m.deliverWithRetry(ctx, outgoing{to: "a@b.test"})
	if attempts != 1 {
		t.Fatalf("percobaan = %d, mau 1", attempts)
	}
}

func TestMaskEmail(t *testing.T) {
	cases := map[string]string{
		"nama@example.test": "n***@example.test",
		"a@example.test":    "a***@example.test",
		"bukan-email":       "***",
	}
	for input, want := range cases {
		if got := maskEmail(input); got != want {
			t.Errorf("maskEmail(%q) = %q, mau %q", input, got, want)
		}
	}
}

func TestCompose_DenganLampiranMemakaiMultipart(t *testing.T) {
	m := newTestMailer(t)
	pdf := []byte("%PDF-1.4 contoh lampiran surat tugas")
	msg, err := m.compose("satgas@example.test", "Surat Tugas", "<p>Halo</p>",
		&Attachment{Filename: "Surat-Tugas\r\nX: y.pdf", ContentType: "application/pdf", Data: pdf})
	if err != nil {
		t.Fatalf("compose: %v", err)
	}

	raw := string(msg.data)
	header, body, ok := strings.Cut(raw, "\r\n\r\n")
	if !ok {
		t.Fatalf("pesan tanpa pemisah header/body: %q", raw)
	}
	mediaType, params, err := mime.ParseMediaType(headerValue(header, "Content-Type"))
	if err != nil || mediaType != "multipart/mixed" {
		t.Fatalf("Content-Type = %q (%v)", headerValue(header, "Content-Type"), err)
	}

	reader := multipart.NewReader(strings.NewReader(body), params["boundary"])
	htmlPart, err := reader.NextPart()
	if err != nil {
		t.Fatalf("bagian HTML: %v", err)
	}
	if !strings.HasPrefix(htmlPart.Header.Get("Content-Type"), "text/html") {
		t.Errorf("bagian pertama bukan HTML: %q", htmlPart.Header.Get("Content-Type"))
	}

	filePart, err := reader.NextPart()
	if err != nil {
		t.Fatalf("bagian lampiran: %v", err)
	}
	if strings.Contains(filePart.Header.Get("Content-Disposition"), "\n") {
		t.Errorf("nama berkas tidak disanitasi: %q", filePart.Header.Get("Content-Disposition"))
	}
	encoded, _ := io.ReadAll(filePart)
	decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(encoded), "\r\n", ""))
	if err != nil || string(decoded) != string(pdf) {
		t.Errorf("isi lampiran berbeda: %q (%v)", decoded, err)
	}
}

func headerValue(header, key string) string {
	for _, line := range strings.Split(header, "\r\n") {
		if name, value, ok := strings.Cut(line, ": "); ok && strings.EqualFold(name, key) {
			return value
		}
	}
	return ""
}
