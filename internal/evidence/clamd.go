package evidence

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

const (
	clamdDefaultTimeout = 30 * time.Second
	clamdMaxResponse    = 4096
	clamdChunkSize      = 32 * 1024
)

// clamdScanner memindai berkas melalui daemon clamd memakai protokol zINSTREAM.
// Implementasi sengaja tanpa dependency eksternal agar go.mod tetap ramping
// dan pemeriksaan kerentanan (SEC-25) tidak bertambah permukaan.
type clamdScanner struct {
	addr    string
	timeout time.Duration
}

// NewClamdScanner membuat Scanner yang terhubung ke clamd pada addr (host:port).
// timeout membatasi satu pemindaian; nilai <= 0 memakai 30 detik.
func NewClamdScanner(addr string, timeout time.Duration) Scanner {
	if timeout <= 0 {
		timeout = clamdDefaultTimeout
	}
	return &clamdScanner{addr: addr, timeout: timeout}
}

// Scan mengirim isi berkas r ke clamd dengan perintah zINSTREAM lalu membaca
// respons yang diakhiri byte NUL.
func (c *clamdScanner) Scan(ctx context.Context, r io.Reader) (bool, string, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return false, "", fmt.Errorf("clamd: koneksi: %w", err)
	}
	defer func() { _ = conn.Close() }()

	deadline := time.Now().Add(c.timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return false, "", fmt.Errorf("clamd: atur batas waktu: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	if _, err := io.WriteString(conn, "zINSTREAM\x00"); err != nil {
		return false, "", fmt.Errorf("clamd: kirim perintah: %w", err)
	}

	// Setiap chunk diawali panjang 4 byte big-endian; chunk panjang 0 menandai
	// akhir stream.
	buf := make([]byte, clamdChunkSize)
	var lenBuf [4]byte
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			binary.BigEndian.PutUint32(lenBuf[:], uint32(n)) //nolint:gosec // n <= len(buf) 32 KiB
			if _, werr := conn.Write(lenBuf[:]); werr != nil {
				return false, "", fmt.Errorf("clamd: kirim panjang chunk: %w", werr)
			}
			if _, werr := conn.Write(buf[:n]); werr != nil {
				return false, "", fmt.Errorf("clamd: kirim isi berkas: %w", werr)
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return false, "", fmt.Errorf("clamd: baca berkas: %w", rerr)
		}
	}
	binary.BigEndian.PutUint32(lenBuf[:], 0)
	if _, err := conn.Write(lenBuf[:]); err != nil {
		return false, "", fmt.Errorf("clamd: kirim penanda akhir: %w", err)
	}

	reader := bufio.NewReader(io.LimitReader(conn, clamdMaxResponse))
	resp, err := reader.ReadBytes(0)
	if err != nil && (!errors.Is(err, io.EOF) || len(resp) == 0) {
		return false, "", fmt.Errorf("clamd: baca respons: %w", err)
	}
	line := strings.TrimSpace(string(bytes.TrimRight(resp, "\x00")))
	return parseClamdResponse(line)
}

// parseClamdResponse menafsirkan respons clamd:
//
//	"stream: OK"                    -> bersih
//	"stream: <signature> FOUND"     -> terinfeksi
//	"stream: <pesan> ERROR"         -> kegagalan pemindaian
func parseClamdResponse(line string) (bool, string, error) {
	body := strings.TrimSpace(strings.TrimPrefix(line, "stream:"))
	switch {
	case body == "OK":
		return true, "", nil
	case strings.HasSuffix(body, " FOUND"):
		signature := strings.TrimSuffix(body, " FOUND")
		if signature == "" {
			signature = line
		}
		return false, signature, nil
	case line == "" || body == "ERROR" || strings.HasSuffix(body, " ERROR") || strings.HasPrefix(line, "UNKNOWN"):
		return false, "", fmt.Errorf("clamd: respons %q", line)
	default:
		return false, "", fmt.Errorf("clamd: respons tidak dikenali %q", line)
	}
}
