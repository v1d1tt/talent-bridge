package httpjson

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestErrorShape(t *testing.T) {
	rec := httptest.NewRecorder()
	Error(rec, http.StatusNotFound, "not_found", "")
	if rec.Code != 404 || strings.TrimSpace(rec.Body.String()) != `{"error":"not_found"}` {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("headers %v", rec.Header())
	}
	rec = httptest.NewRecorder()
	Error(rec, 400, "bad", "Why.")
	if strings.TrimSpace(rec.Body.String()) != `{"error":"bad","message":"Why."}` {
		t.Fatalf("got %q", rec.Body.String())
	}
}

func TestParseUUID(t *testing.T) {
	if _, ok := ParseUUID("6f1c2d3e-4a5b-4c6d-8e7f-0a1b2c3d4e5f"); !ok {
		t.Fatal("valid UUID refused")
	}
	for _, s := range []string{"", "6f1c2d3e4a5b4c6d8e7f0a1b2c3d4e5f", "not-a-uuid-not-a-uuid-not-a-uuid-xx"} {
		if _, ok := ParseUUID(s); ok {
			t.Fatalf("%q accepted", s)
		}
	}
}

func TestDecode(t *testing.T) {
	var v struct{ A int }
	cases := []struct {
		body   string
		max    int64
		ok     bool
		code   int
		reason string
	}{
		{`{"A":1}`, 64, true, 200, ""},
		{`{"B":1}`, 64, false, 400, "bad_json"},
		{`{"A":1}`, 3, false, 413, "too_large"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", strings.NewReader(c.body))
		if got := Decode(rec, r, &v, c.max); got != c.ok || rec.Code != c.code || !strings.Contains(rec.Body.String(), c.reason) {
			t.Fatalf("%s: ok=%v code=%d body=%q", c.body, got, rec.Code, rec.Body.String())
		}
	}
}
