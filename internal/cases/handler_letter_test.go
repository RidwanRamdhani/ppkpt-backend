package cases

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

type fakeLetterBackend struct {
	previewInput AssignInput
	previewErr   error
	downloadIP   string
	draft        bool
	uploaded     []byte
	uploadedName string
}

func (f *fakeLetterBackend) PreviewLetter(_ context.Context, _ Actor, _ int64, input AssignInput) ([]byte, string, error) {
	f.previewInput = input
	if f.previewErr != nil {
		return nil, "", f.previewErr
	}
	return []byte("%PDF-1.4 pratinjau"), "Surat-Tugas-20481735.pdf", nil
}

func (f *fakeLetterBackend) LatestLetter(_ context.Context, _ Actor, reportID int64) (LetterSummary, error) {
	if reportID != 1 {
		return LetterSummary{}, httpx.ErrNotFound()
	}
	return LetterSummary{ID: 5, LetterNumber: "001/ST/2026"}, nil
}

func (f *fakeLetterBackend) LetterPDF(_ context.Context, _ Actor, _ int64, draft bool, ip string) ([]byte, string, error) {
	f.downloadIP = ip
	f.draft = draft
	return []byte("%PDF-1.4 final"), "Surat-Tugas-20481735.pdf", nil
}

func (f *fakeLetterBackend) LetterDefaults(context.Context, Actor) (LetterDefaults, error) {
	return LetterDefaults{ChairName: "Ketua", ChairNIP: "123"}, nil
}

func (f *fakeLetterBackend) UploadSignedLetter(_ context.Context, _ Actor, _ int64, pdf []byte, filename, _ string) (LetterSummary, error) {
	f.uploaded, f.uploadedName = pdf, filename
	return LetterSummary{ID: 5, Status: LetterStatusSent}, nil
}

func (f *fakeLetterBackend) PendingLetters(context.Context, Actor) (PendingLetterList, error) {
	return PendingLetterList{Items: []PendingLetter{{CaseID: 1, CaseNumber: "20481735", LetterSummary: LetterSummary{ID: 5}}}}, nil
}

func letterRequest(method, path, body string) *http.Request {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	req.SetPathValue("id", "1")
	return req.WithContext(auth.WithPrincipal(req.Context(), &auth.Principal{UserID: 10, Role: auth.RoleAdmin}))
}

func TestLetterHandlerPreview_MengirimPDFInline(t *testing.T) {
	backend := &fakeLetterBackend{}
	h := NewLetterHandler(backend, nil)
	rec := httptest.NewRecorder()
	h.Preview(rec, letterRequest(http.MethodPost, "/api/cases/1/assignment-letter/preview",
		`{"user_id":3,"letter":{"letter_number":"001","letter_date":"2026-12-17","chair_name":"K","chair_nip":"1","members":[{"user_id":4,"nip":"9"}]}}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/pdf" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("header = %v", rec.Header())
	}
	if backend.previewInput.Letter == nil || len(backend.previewInput.Letter.Members) != 1 ||
		backend.previewInput.Letter.Members[0].NIP != "9" {
		t.Errorf("input tidak diteruskan: %+v", backend.previewInput)
	}
}

func TestLetterHandlerPreview_ValidasiDiteruskan(t *testing.T) {
	appErr := httpx.ErrValidation("Data surat tugas belum lengkap atau tidak valid.")
	appErr.Fields = map[string]string{"letter.letter_number": "Nomor surat wajib diisi."}
	h := NewLetterHandler(&fakeLetterBackend{previewErr: appErr}, nil)
	rec := httptest.NewRecorder()
	h.Preview(rec, letterRequest(http.MethodPost, "/x", `{"user_id":3}`))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "letter.letter_number") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestLetterHandlerDownload_DefaultAttachment(t *testing.T) {
	h := NewLetterHandler(&fakeLetterBackend{}, nil)
	rec := httptest.NewRecorder()
	h.Download(rec, letterRequest(http.MethodGet, "/api/cases/1/assignment-letter/pdf", ""))
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("status = %d header = %v", rec.Code, rec.Header())
	}
	if !strings.HasPrefix(rec.Body.String(), "%PDF") {
		t.Errorf("body bukan PDF: %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	backend := &fakeLetterBackend{}
	h = NewLetterHandler(backend, nil)
	h.Download(rec, letterRequest(http.MethodGet, "/api/cases/1/assignment-letter/pdf?inline=1&draft=1", ""))
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") {
		t.Errorf("inline=1 diabaikan: %v", rec.Header())
	}
	if !backend.draft {
		t.Errorf("draft=1 tidak diteruskan")
	}
}

func multipartLetterRequest(t *testing.T, field, filename string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(content)
	_ = mw.Close()
	req := letterRequest(http.MethodPost, "/api/cases/1/assignment-letter/signed", body.String())
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestLetterHandlerUploadSigned(t *testing.T) {
	backend := &fakeLetterBackend{}
	h := NewLetterHandler(backend, nil)
	rec := httptest.NewRecorder()
	h.UploadSigned(rec, multipartLetterRequest(t, "file", "surat-ttd.pdf", []byte("%PDF-1.4 ttd")))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"TERKIRIM"`) {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if string(backend.uploaded) != "%PDF-1.4 ttd" || backend.uploadedName != "surat-ttd.pdf" {
		t.Errorf("berkas tidak diteruskan: %q %q", backend.uploaded, backend.uploadedName)
	}

	rec = httptest.NewRecorder()
	h.UploadSigned(rec, multipartLetterRequest(t, "lain", "x.pdf", []byte("%PDF")))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"file"`) {
		t.Fatalf("tanpa field file: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLetterHandlerPending(t *testing.T) {
	h := NewLetterHandler(&fakeLetterBackend{}, nil)
	rec := httptest.NewRecorder()
	h.Pending(rec, letterRequest(http.MethodGet, "/api/admin/assignment-letters/pending", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"case_number":"20481735"`) {
		t.Fatalf("pending: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLetterHandlerLatestDanDefaults(t *testing.T) {
	h := NewLetterHandler(&fakeLetterBackend{}, nil)
	rec := httptest.NewRecorder()
	h.Latest(rec, letterRequest(http.MethodGet, "/api/cases/1/assignment-letter", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"letter_number":"001/ST/2026"`) {
		t.Fatalf("latest: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.Defaults(rec, letterRequest(http.MethodGet, "/api/admin/assignment-letter-defaults", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"chair_nip":"123"`) {
		t.Fatalf("defaults: %d %s", rec.Code, rec.Body.String())
	}
}

func TestLetterHandler_TanpaSesi401(t *testing.T) {
	h := NewLetterHandler(&fakeLetterBackend{}, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/cases/1/assignment-letter", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	h.Latest(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}
