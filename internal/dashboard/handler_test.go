package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

type fakeBackend struct {
	summary      SummaryResponse
	distribution DistributionResponse
	workload     WorkloadResponse
	err          error

	calls     int
	gotActor  Actor
	gotFilter Filter
}

func (f *fakeBackend) Summary(_ context.Context, actor Actor, filter Filter) (SummaryResponse, error) {
	f.calls++
	f.gotActor = actor
	f.gotFilter = filter
	return f.summary, f.err
}

func (f *fakeBackend) Distribution(_ context.Context, actor Actor, filter Filter) (DistributionResponse, error) {
	f.calls++
	f.gotActor = actor
	f.gotFilter = filter
	return f.distribution, f.err
}

func (f *fakeBackend) Workload(_ context.Context, actor Actor) (WorkloadResponse, error) {
	f.calls++
	f.gotActor = actor
	return f.workload, f.err
}

func testHandler(backend Backend, now time.Time) *Handler {
	h := NewHandler(backend, nil)
	h.now = func() time.Time { return now }
	return h
}

func withPrincipal(r *http.Request, p *auth.Principal) *http.Request {
	return r.WithContext(auth.WithPrincipal(r.Context(), p))
}

func TestHandler_Summary(t *testing.T) {
	backend := &fakeBackend{summary: SummaryResponse{
		TotalCases:   3,
		ByStatus:     []Bucket{{Label: "DILAPORKAN", Count: 3}},
		MonthlyTrend: []MonthBucket{{Month: "2026-03", Count: 3}},
	}}
	now := time.Date(2026, time.November, 15, 10, 0, 0, 0, deadline.Jakarta)
	h := testHandler(backend, now)

	req := httptest.NewRequest(http.MethodGet, "/api/dashboard/summary?period=month&year=2026&month=3", nil)
	req = withPrincipal(req, &auth.Principal{UserID: 7, Role: auth.RoleSatgas})
	rec := httptest.NewRecorder()

	h.Summary(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s), ingin 200", rec.Code, rec.Body.String())
	}
	var body SummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.TotalCases != 3 {
		t.Errorf("total_cases = %d, ingin 3", body.TotalCases)
	}
	if backend.gotActor.UserID != 7 || backend.gotActor.Role != auth.RoleSatgas {
		t.Errorf("actor = %+v", backend.gotActor)
	}
	if backend.gotFilter.Kind != PeriodMonth || backend.gotFilter.Month != 3 || backend.gotFilter.Year != 2026 {
		t.Errorf("filter = %+v", backend.gotFilter)
	}
}

func TestHandler_MenolakFilterTidakValid(t *testing.T) {
	backend := &fakeBackend{}
	now := time.Date(2026, time.November, 15, 10, 0, 0, 0, deadline.Jakarta)
	h := testHandler(backend, now)

	req := httptest.NewRequest(http.MethodGet, "/api/dashboard/summary?period=week", nil)
	req = withPrincipal(req, &auth.Principal{UserID: 7, Role: auth.RoleSatgas})
	rec := httptest.NewRecorder()

	h.Summary(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, ingin 422", rec.Code)
	}
	if backend.calls != 0 {
		t.Errorf("backend dipanggil %d kali, ingin 0", backend.calls)
	}
	for _, want := range []string{httpx.CodeValidation, "period"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("body tidak memuat %q: %s", want, rec.Body.String())
		}
	}
}

func TestHandler_MemetakanErrorLayanan(t *testing.T) {
	backend := &fakeBackend{err: httpx.ErrForbidden()}
	now := time.Date(2026, time.November, 15, 10, 0, 0, 0, deadline.Jakarta)
	h := testHandler(backend, now)

	req := httptest.NewRequest(http.MethodGet, "/api/dashboard/workload", nil)
	req = withPrincipal(req, &auth.Principal{UserID: 8, Role: auth.RolePejabat})
	rec := httptest.NewRecorder()

	h.Workload(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, ingin 403", rec.Code)
	}
}

func TestHandler_TanpaPrincipalUnauthorized(t *testing.T) {
	backend := &fakeBackend{}
	h := NewHandler(backend, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/dashboard/summary", nil)
	rec := httptest.NewRecorder()

	h.Summary(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, ingin 401", rec.Code)
	}
	if backend.calls != 0 {
		t.Errorf("backend dipanggil tanpa principal")
	}
}
