// Package health serves GET /api/health: is the server up, and can it reach
// the database with the migrated schema?
package health

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// Probe checks the database. It returns the applied schema (migration) version.
type Probe interface {
	Probe(ctx context.Context) (schemaVersion int64, err error)
}

// Report is the JSON body of GET /api/health.
type Report struct {
	Status   string   `json:"status"`  // "ok" or "degraded"
	Version  string   `json:"version"` // git commit of the running build
	Database Database `json:"database"`
}

// Database is the database part of a Report.
type Database struct {
	Status        string `json:"status"` // "up" or "down"
	LatencyMS     int64  `json:"latency_ms"`
	SchemaVersion int64  `json:"schema_version"`
}

// probeTimeout is long enough for a Neon compute to wake from scale-to-zero.
const probeTimeout = 10 * time.Second

// cacheTTL is how long a probe result is reused. The route is public and the
// database pool is small (4 connections), so a flood of health requests must
// not become a flood of database queries: at most one probe runs per
// instance in this time, whatever the request rate.
const cacheTTL = 5 * time.Second

// Handler returns the health handler. It answers 200 when the database is up
// and 503 when it is not. The error text goes to the log, never to the client.
// The database is probed at most once every cacheTTL; requests in between get
// the last result, in the same shape.
func Handler(p Probe, version string) http.Handler {
	return handlerAt(p, version, cacheTTL, time.Now)
}

func handlerAt(p Probe, version string, ttl time.Duration, now func() time.Time) http.Handler {
	var (
		mu     sync.Mutex // held during a probe: requests that arrive meanwhile wait for its result
		at     time.Time
		cached *result
	)
	check := func(r *http.Request) result {
		mu.Lock()
		defer mu.Unlock()
		if cached != nil && now().Sub(at) < ttl {
			return *cached
		}
		// The probe is shared, so it must not end with the first caller's request.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), probeTimeout)
		defer cancel()
		start := time.Now()
		schema, err := p.Probe(ctx)
		res := result{schema: schema, latency: time.Since(start).Milliseconds(), err: err}
		if err != nil {
			slog.ErrorContext(ctx, "health: database probe failed", "err", err)
		}
		cached, at = &res, now()
		return res
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := check(r)
		rep := Report{
			Status:   "ok",
			Version:  version,
			Database: Database{Status: "up", LatencyMS: res.latency, SchemaVersion: res.schema},
		}
		code := http.StatusOK
		if res.err != nil {
			rep.Status, rep.Database.Status, rep.Database.SchemaVersion = "degraded", "down", 0
			code = http.StatusServiceUnavailable
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(rep)
	})
}

// result is one probe's outcome.
type result struct {
	schema  int64
	latency int64 // milliseconds the probe took
	err     error
}
