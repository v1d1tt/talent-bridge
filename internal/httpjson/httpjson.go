// Package httpjson holds the JSON response and request helpers that every
// API handler package uses. One copy keeps the wire format (headers, error
// body shape, UUID rules) the same on every endpoint.
package httpjson

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"
)

// Write sends v as JSON with the given status. API answers are never cached.
func Write(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// Error sends {"error": reason, "message": message}. An empty message is left out.
func Error(w http.ResponseWriter, code int, reason, message string) {
	body := map[string]string{"error": reason}
	if message != "" {
		body["message"] = message
	}
	Write(w, code, body)
}

// ParseUUID reads a canonical 36-character UUID from a path or query value.
func ParseUUID(s string) (pgtype.UUID, bool) {
	var u pgtype.UUID
	if len(s) != 36 || u.Scan(s) != nil {
		return u, false
	}
	return u, true
}

// SaveKey reads the Idempotency-Key header: the random UUID a page gives one
// save, so the same save sent twice stores one row. No header gives a key
// that is not Valid; ok is false for a header that is not a UUID.
func SaveKey(r *http.Request) (key pgtype.UUID, ok bool) {
	h := r.Header.Get("Idempotency-Key")
	if h == "" {
		return key, true
	}
	return ParseUUID(h)
}

// Decode reads a JSON body of at most maxBytes into v and refuses unknown
// fields. On failure it writes 413 too_large or 400 bad_json and returns false.
func Decode(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			Error(w, http.StatusRequestEntityTooLarge, "too_large", "The request is too large.")
		} else {
			Error(w, http.StatusBadRequest, "bad_json", "The request is not valid JSON for this endpoint.")
		}
		return false
	}
	return true
}
