package evidence

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

func TestNoopScanner_SelaluBersih(t *testing.T) {
	clean, signature, err := NoopScanner{}.Scan(context.Background(), strings.NewReader("apa saja"))
	if err != nil || !clean || signature != "" {
		t.Fatalf("NoopScanner = clean:%v sig:%q err:%v", clean, signature, err)
	}
}

// fakeScanner memberi hasil tetap untuk pengujian Validate.
type fakeScanner struct {
	clean     bool
	signature string
	err       error
	seen      []byte
}

func (f *fakeScanner) Scan(_ context.Context, r io.Reader) (bool, string, error) {
	f.seen, _ = io.ReadAll(r)
	return f.clean, f.signature, f.err
}

func TestValidate_MenolakBerkasYangDitandaiScanner(t *testing.T) {
	scanner := &fakeScanner{clean: false, signature: "Eicar-Signature"}
	svc := newTestService(t, &fakeStore{}, Options{
		MaxUploadBytes: 1 << 20, MaxFiles: 10, Scanner: scanner,
	})
	headers := multipartHeaders(t, []testFile{{name: "laporan.pdf", content: []byte(pdfContent)}})

	_, err := svc.Validate(context.Background(), headers)
	if err == nil {
		t.Fatal("berkas terinfeksi harus ditolak")
	}
	var malware *MalwareError
	if !errors.As(err, &malware) {
		t.Fatalf("error = %T (%v), ingin *MalwareError", err, err)
	}
	if malware.FileName != "laporan.pdf" || malware.Signature != "Eicar-Signature" {
		t.Fatalf("MalwareError = %+v", malware)
	}
	if string(scanner.seen) != pdfContent {
		t.Errorf("scanner menerima isi %q, ingin %q", scanner.seen, pdfContent)
	}
}

func TestValidate_FailOpenSaatScannerGagal(t *testing.T) {
	scanner := &fakeScanner{err: errors.New("clamd tidak terjangkau")}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	svc := NewService(&fakeStore{}, nil, logger, Options{
		MaxUploadBytes: 1 << 20, MaxFiles: 10, Scanner: scanner,
	})
	headers := multipartHeaders(t, []testFile{{name: "bukti.pdf", content: []byte(pdfContent)}})

	files, err := svc.Validate(context.Background(), headers)
	if err != nil {
		t.Fatalf("kegagalan scanner harus fail-open, dapat error: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("jumlah berkas = %d, ingin 1", len(files))
	}
	if !strings.Contains(logs.String(), "pemindaian antivirus gagal") {
		t.Errorf("log peringatan tidak tercatat: %s", logs.String())
	}
}

func TestValidate_FailOpenSaatClamdTidakTerjangkau(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	svc := NewService(&fakeStore{}, nil, logger, Options{
		MaxUploadBytes: 1 << 20, MaxFiles: 10,
		Scanner: NewClamdScanner(addr, 500*time.Millisecond),
	})
	headers := multipartHeaders(t, []testFile{{name: "bukti.png", content: []byte(pngContent)}})

	files, err := svc.Validate(context.Background(), headers)
	if err != nil || len(files) != 1 {
		t.Fatalf("fail-open gagal: files=%d err=%v", len(files), err)
	}
	if !strings.Contains(logs.String(), "pemindaian antivirus gagal") {
		t.Errorf("log peringatan tidak tercatat: %s", logs.String())
	}
}

func TestValidate_BerkasTidakDidukungTidakDiteruskanKeScanner(t *testing.T) {
	scanner := &fakeScanner{clean: true}
	svc := newTestService(t, &fakeStore{}, Options{
		MaxUploadBytes: 1 << 20, MaxFiles: 10, Scanner: scanner,
	})
	headers := multipartHeaders(t, []testFile{{name: "laporan.pdf", content: []byte(exeContent)}})

	if _, err := svc.Validate(context.Background(), headers); err == nil {
		t.Fatal("exe yang dinamai .pdf harus ditolak")
	}
	if len(scanner.seen) != 0 {
		t.Errorf("scanner tidak boleh dipanggil untuk tipe tidak didukung, menerima %d byte", len(scanner.seen))
	}
}

// fakeClamd menjalankan server TCP palsu yang menerima protokol zINSTREAM dan
// membalas dengan response.
func fakeClamd(t *testing.T, response string) (addr string, received <-chan []byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	ch := make(chan []byte, 1)
	received = ch
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()

		reader := bufio.NewReader(conn)
		if _, err := reader.ReadString(0); err != nil {
			return
		}
		var data bytes.Buffer
		var lenBuf [4]byte
		for {
			if _, err := io.ReadFull(reader, lenBuf[:]); err != nil {
				break
			}
			n := binary.BigEndian.Uint32(lenBuf[:])
			if n == 0 {
				break
			}
			chunk := make([]byte, n)
			if _, err := io.ReadFull(reader, chunk); err != nil {
				break
			}
			data.Write(chunk)
		}
		ch <- data.Bytes()
		_, _ = conn.Write([]byte(response))
	}()
	return ln.Addr().String(), received
}

func TestClamdScanner_Bersih(t *testing.T) {
	addr, received := fakeClamd(t, "stream: OK\x00")
	content := []byte("%PDF-1.7 isi bersih")
	clean, signature, err := NewClamdScanner(addr, 2*time.Second).Scan(context.Background(), bytes.NewReader(content))
	if err != nil || !clean || signature != "" {
		t.Fatalf("Scan = clean:%v sig:%q err:%v", clean, signature, err)
	}
	if got := <-received; !bytes.Equal(got, content) {
		t.Errorf("clamd menerima %q, ingin %q", got, content)
	}
}

func TestClamdScanner_Terinfeksi(t *testing.T) {
	addr, received := fakeClamd(t, "stream: Win.Test.EICAR_HDB-1 FOUND\x00")
	content := []byte("%PDF-1.4 ...EICAR...")
	clean, signature, err := NewClamdScanner(addr, 2*time.Second).Scan(context.Background(), bytes.NewReader(content))
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if clean || signature != "Win.Test.EICAR_HDB-1" {
		t.Fatalf("Scan = clean:%v sig:%q, ingin terinfeksi", clean, signature)
	}
	if got := <-received; !bytes.Equal(got, content) {
		t.Errorf("clamd menerima %q, ingin %q", got, content)
	}
}

func TestClamdScanner_ResponsError(t *testing.T) {
	addr, _ := fakeClamd(t, "stream: INSTREAM size limit exceeded. ERROR\x00")
	_, _, err := NewClamdScanner(addr, 2*time.Second).Scan(context.Background(), bytes.NewReader([]byte("isi")))
	if err == nil {
		t.Fatal("respons ERROR harus menjadi error scanner")
	}
}

func TestClamdScanner_TidakTerjangkau(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	_, _, err = NewClamdScanner(addr, 500*time.Millisecond).Scan(context.Background(), bytes.NewReader([]byte("isi")))
	if err == nil {
		t.Fatal("clamd yang tidak terjangkau harus menghasilkan error")
	}
}

func TestClamdScanner_Timeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		close(done)
		_ = ln.Close()
	})
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		<-done
	}()

	start := time.Now()
	_, _, err = NewClamdScanner(ln.Addr().String(), 100*time.Millisecond).
		Scan(context.Background(), bytes.NewReader([]byte("isi")))
	if err == nil {
		t.Fatal("clamd yang tidak membalas harus timeout")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout terlalu lama: %s", elapsed)
	}
}
