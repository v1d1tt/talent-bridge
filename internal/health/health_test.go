package health_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/v1d1tt/talent-bridge/internal/health"
)

// fakeProbe stands in for the database. It returns a fixed schema version or error.
type fakeProbe struct {
	version int64
	err     error
}

func (f fakeProbe) Probe(context.Context) (int64, error) { return f.version, f.err }

func TestHandler(t *testing.T) {
	tests := []struct {
		name       string
		probe      health.Probe
		wantCode   int
		wantStatus string
		wantDB     string
		wantSchema int64
	}{
		{"database up", fakeProbe{version: 1}, http.StatusOK, "ok", "up", 1},
		{"database down", fakeProbe{err: errors.New("dial tcp: connection refused")}, http.StatusServiceUnavailable, "degraded", "down", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			health.Handler(tc.probe, "test-sha").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))

			if rec.Code != tc.wantCode {
				t.Fatalf("status code = %d, want %d", rec.Code, tc.wantCode)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", ct)
			}
			if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", cc)
			}
			var got health.Report
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("body is not JSON: %v", err)
			}
			if got.Status != tc.wantStatus || got.Database.Status != tc.wantDB || got.Database.SchemaVersion != tc.wantSchema {
				t.Errorf("report = %+v, want status %q, database %q, schema %d", got, tc.wantStatus, tc.wantDB, tc.wantSchema)
			}
			if got.Version != "test-sha" {
				t.Errorf("version = %q, want test-sha", got.Version)
			}
		})
	}
}

func TestHandlerHidesErrorText(t *testing.T) {
	rec := httptest.NewRecorder()
	secret := "password authentication failed for user neondb_owner"
	health.Handler(fakeProbe{err: errors.New(secret)}, "x").ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if body := rec.Body.String(); strings.Contains(body, "neondb_owner") {
		t.Errorf("response leaks the database error: %s", body)
	}
}

// countingProbe counts how often the database is asked.
type countingProbe struct {
	calls atomic.Int32
	err   error
}

func (c *countingProbe) Probe(context.Context) (int64, error) {
	c.calls.Add(1)
	return 7, c.err
}

// The route is public and the pool is small: many requests in a few seconds
// run one probe, and the answer keeps its shape.
func TestHandlerCachesTheProbe(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	p := &countingProbe{}
	h := health.HandlerAt(p, "sha", 5*time.Second, clock)
	get := func() health.Report {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var rep health.Report
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		return rep
	}

	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() { _ = get() })
	}
	wg.Wait()
	now = now.Add(4 * time.Second)
	if rep := get(); rep.Database.Status != "up" || rep.Database.SchemaVersion != 7 || rep.Version != "sha" {
		t.Errorf("cached report = %+v", rep)
	}
	if n := p.calls.Load(); n != 1 {
		t.Fatalf("probes in 4 s = %d, want 1", n)
	}
	now = now.Add(2 * time.Second) // 6 s after the first probe
	get()
	if n := p.calls.Load(); n != 2 {
		t.Errorf("probes after the cache ended = %d, want 2", n)
	}
}

// A failed probe is cached too, so a database that is down is not hit by
// every health request, and it still answers 503 without the error text.
func TestHandlerCachesAFailedProbe(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	p := &countingProbe{err: errors.New("connection refused")}
	h := health.HandlerAt(p, "sha", 5*time.Second, func() time.Time { return now })
	for range 3 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
		if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), "refused") {
			t.Fatalf("down: %d %s", rec.Code, rec.Body)
		}
	}
	if n := p.calls.Load(); n != 1 {
		t.Errorf("probes = %d, want 1", n)
	}
}
