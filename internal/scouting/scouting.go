// Package scouting serves the coach's scouting list and contact requests
// (ADR 0005).
//
//	GET  /api/scouting                          coach: one page of findable athletes, filtered, best score first
//	POST /api/contact-requests                  coach: send a request to a findable athlete
//	GET  /api/contact-requests/sent             coach: own sent requests; the athlete's shared details once accepted
//	POST /api/contact-requests/{id}/withdraw    coach: withdraw own pending request
//	GET  /api/contact-requests/inbox            athlete: own requests; the coach's shared details once accepted
//	POST /api/contact-requests/{id}/accept      athlete: accept own pending request
//	POST /api/contact-requests/{id}/decline     athlete: decline own pending request
//
// Privacy: an athlete's details reach a coach only as profile.CoachView
// (no contact field), plus, for an accepted request only, the contact
// details the athlete chose to share. The queries gate those on the state.
package scouting

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/profile"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// Page sizes.
const (
	DefaultLimit = 20 // athletes per page
	MaxLimit     = 50
	listCap      = 100 // newest requests in the inbox and the sent list
	maxBodyBytes = 8 << 10
	MaxMessage   = 500
)

// Limits are the abuse limits per coach (owner, 2026-11-30, for requests).
type Limits struct {
	PerDay     int // new requests in any 24 hours
	MaxPending int // pending requests at one time
	// ListPerMinute caps list pages per coach per minute, per server
	// instance, so one account cannot scrape every athlete's card at
	// speed. 0 means no cap.
	ListPerMinute int
}

// DefaultLimits: 10 new requests a day, 30 pending at once, 30 list pages a minute.
var DefaultLimits = Limits{PerDay: 10, MaxPending: 30, ListPerMinute: 30}

// Service reads the list and keeps the requests. Athlete cards come from
// the profile service only.
type Service struct {
	db       *database.DB
	profiles *profile.Service
	limits   Limits

	mu    sync.Mutex
	pages map[string]*minute // coach id -> this minute's list pages

	// afterCount runs between counting a coach's requests and inserting a
	// new one. Tests set it (export_test.go) to widen the race window.
	afterCount func()
}

// New returns the service.
func New(db *database.DB, profiles *profile.Service, limits Limits) *Service {
	return &Service{db: db, profiles: profiles, limits: limits}
}

// Disabled answers 503 on every route: the server has no database.
func Disabled() *Service { return &Service{} }

// refusal is a request the service refuses: HTTP code, a stable reason for
// the page, and plain English.
type refusal struct {
	code            int
	reason, message string
}

func (e *refusal) Error() string { return e.reason + ": " + e.message }

func refuse(reason, format string, a ...any) *refusal {
	return &refusal{http.StatusUnprocessableEntity, reason, fmt.Sprintf(format, a...)}
}

// ---------------------------------------------------------------- the list

type shotBestJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Best int    `json:"best"`
}

// rowJSON is one athlete in the list: the public card, as built for every
// coach-facing answer, and the scores.
type rowJSON struct {
	Athlete   profile.CoachView `json:"athlete"`
	BestScore *int              `json:"best_score"` // of the shot filter, or of any shot; null: no scored session
	Shots     []shotBestJSON    `json:"shots"`      // best score per shot, best first
}

type optionJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type listJSON struct {
	Athletes []rowJSON `json:"athletes"`
	Next     *string   `json:"next"` // pass as ?after= for the next page; null on the last
	Options  struct {
		AgeBands []optionJSON `json:"age_bands"`
		Regions  []optionJSON `json:"regions"`
	} `json:"options"`
}

// cursor is the (best, athlete id) of the last row of a page.
type cursor struct {
	Best int    `json:"b"`
	ID   string `json:"i"`
}

type minute struct {
	start time.Time
	n     int
}

// allowPage counts one list page for a coach in a fixed one-minute window.
func (s *Service) allowPage(coach string) bool {
	if s.limits.ListPerMinute <= 0 {
		return true
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pages == nil || len(s.pages) > 10_000 { // a crude cap on memory
		s.pages = map[string]*minute{}
	}
	m := s.pages[coach]
	if m == nil || now.Sub(m.start) >= time.Minute {
		m = &minute{start: now}
		s.pages[coach] = m
	}
	m.n++
	return m.n <= s.limits.ListPerMinute
}

// List serves GET /api/scouting?shot=&min=&max=&region=&age_band=&limit=&after=.
// Guard it with Roles(coach).
func (s *Service) List(w http.ResponseWriter, r *http.Request) {
	_, sess, ok := s.user(w, r)
	if !ok {
		return
	}
	if !s.allowPage(sess.User.ID) {
		slog.WarnContext(r.Context(), "scouting: list rate limit", "coach", sess.User.ID)
		writeRefusal(w, &refusal{http.StatusTooManyRequests, "busy", "Too many pages in a minute. Wait a moment, then try again."})
		return
	}
	ctx := r.Context()
	q := s.db.Queries
	bands, err := q.ListAgeBands(ctx)
	if err != nil {
		s.internal(w, r, "list age bands", err)
		return
	}
	regions, err := q.ListRegions(ctx)
	if err != nil {
		s.internal(w, r, "list regions", err)
		return
	}
	params, err := s.filters(ctx, r, bands, regions)
	if s.failed(w, r, "read filters", err) {
		return
	}

	rows, err := q.ScoutingPage(ctx, params)
	if err != nil {
		s.internal(w, r, "scouting page", err)
		return
	}
	more := len(rows) == int(params.RowLimit)
	if more {
		rows = rows[:len(rows)-1] // the extra row only says there is a next page
	}
	ids := make([]pgtype.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.UserID)
	}
	cards, err := s.profiles.CoachViews(ctx, ids)
	if err != nil {
		s.internal(w, r, "coach views", err)
		return
	}
	scores, err := q.ScoutingBestScores(ctx, ids)
	if err != nil {
		s.internal(w, r, "best scores", err)
		return
	}
	shots := map[pgtype.UUID][]shotBestJSON{}
	for _, b := range scores {
		shots[b.UserID] = append(shots[b.UserID], shotBestJSON{b.Code, b.Name, int(b.Best)})
	}

	out := listJSON{Athletes: make([]rowJSON, 0, len(rows))}
	for _, row := range rows {
		card, ok := cards[row.UserID]
		if !ok {
			continue // the profile was deleted between the two queries
		}
		item := rowJSON{Athlete: card, Shots: shots[row.UserID]}
		if item.Shots == nil {
			item.Shots = []shotBestJSON{}
		}
		if row.Best >= 0 {
			b := int(row.Best)
			item.BestScore = &b
		}
		out.Athletes = append(out.Athletes, item)
	}
	if more && len(rows) > 0 {
		last := rows[len(rows)-1]
		b, _ := json.Marshal(cursor{int(last.Best), last.UserID.String()})
		next := base64.RawURLEncoding.EncodeToString(b)
		out.Next = &next
	}
	for _, b := range bands {
		out.Options.AgeBands = append(out.Options.AgeBands, optionJSON{b.Code, b.Name})
	}
	for _, x := range regions {
		out.Options.Regions = append(out.Options.Regions, optionJSON{x.Code, x.Name})
	}
	writeJSON(w, http.StatusOK, out)
}

// filters reads and checks the query string. An empty value means "any".
func (s *Service) filters(ctx context.Context, r *http.Request, bands []store.AgeBand, regions []store.Region) (store.ScoutingPageParams, error) {
	v := r.URL.Query()
	p := store.ScoutingPageParams{RowLimit: DefaultLimit + 1}
	if code := v.Get("shot"); code != "" {
		shot, err := s.db.Queries.GetShotByCode(ctx, code)
		if errors.Is(err, pgx.ErrNoRows) {
			return p, refuse("bad_shot", "Pick a shot from the list.")
		}
		if err != nil {
			return p, err
		}
		p.ShotID = pgtype.Int2{Int16: shot.ID, Valid: true}
	}
	if code := v.Get("region"); code != "" {
		if !slices.ContainsFunc(regions, func(x store.Region) bool { return x.Code == code }) {
			return p, refuse("bad_region", "Pick a region from the list.")
		}
		p.Region = pgtype.Text{String: code, Valid: true}
	}
	if code := v.Get("age_band"); code != "" {
		if !slices.ContainsFunc(bands, func(b store.AgeBand) bool { return b.Code == code }) {
			return p, refuse("bad_age_band", "Pick an age band from the list.")
		}
		p.AgeBand = pgtype.Text{String: code, Valid: true}
	}
	for name, dst := range map[string]*pgtype.Int4{"min": &p.MinScore, "max": &p.MaxScore} {
		raw := v.Get(name)
		if raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 100 {
			return p, refuse("bad_score", "A score is a whole number from 0 to 100.")
		}
		*dst = pgtype.Int4{Int32: int32(n), Valid: true}
	}
	if p.MinScore.Valid && p.MaxScore.Valid && p.MinScore.Int32 > p.MaxScore.Int32 {
		return p, refuse("bad_score", "The lowest score is above the highest.")
	}
	if raw := v.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > MaxLimit {
			return p, refuse("bad_limit", "Ask for 1 to %d athletes a page.", MaxLimit)
		}
		p.RowLimit = int32(n) + 1
	}
	if raw := v.Get("after"); raw != "" {
		badCursor := &refusal{http.StatusBadRequest, "bad_cursor", "The page link is not valid. Start from the first page."}
		b, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil {
			return p, badCursor
		}
		var c cursor
		if json.Unmarshal(b, &c) != nil || c.Best < -1 || c.Best > 100 || p.AfterID.Scan(c.ID) != nil || len(c.ID) != 36 {
			return p, badCursor
		}
		p.AfterBest = pgtype.Int4{Int32: int32(c.Best), Valid: true}
	}
	return p, nil
}

// ---------------------------------------------------------------- helpers

// user returns the signed-in user's id. Guard puts the session there.
func (s *Service) user(w http.ResponseWriter, r *http.Request) (pgtype.UUID, *auth.Session, bool) {
	var uid pgtype.UUID
	if s.db == nil {
		writeRefusal(w, &refusal{http.StatusServiceUnavailable, "unavailable", ""})
		return uid, nil, false
	}
	sess, ok := auth.SessionFrom(r.Context())
	if !ok || uid.Scan(sess.User.ID) != nil {
		writeRefusal(w, &refusal{http.StatusInternalServerError, "internal", ""})
		return uid, nil, false
	}
	return uid, sess, true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeRefusal(w, &refusal{http.StatusRequestEntityTooLarge, "too_large", "The request is too large."})
		} else {
			writeRefusal(w, &refusal{http.StatusBadRequest, "bad_json", "The request is not valid JSON for this endpoint."})
		}
		return false
	}
	return true
}

// failed writes the answer for a non-nil err and reports whether it did.
func (s *Service) failed(w http.ResponseWriter, r *http.Request, what string, err error) bool {
	if err == nil {
		return false
	}
	var rf *refusal
	if errors.As(err, &rf) {
		writeRefusal(w, rf)
		return true
	}
	s.internal(w, r, what, err)
	return true
}

func (s *Service) internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, context.Canceled) {
		return // the browser went away
	}
	slog.ErrorContext(r.Context(), "scouting: "+what, "err", err)
	writeRefusal(w, &refusal{http.StatusInternalServerError, "internal", ""})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeRefusal(w http.ResponseWriter, rf *refusal) {
	body := map[string]string{"error": rf.reason}
	if rf.message != "" {
		body["message"] = rf.message
	}
	writeJSON(w, rf.code, body)
}

// trimLines trims each line's end and the whole text, and makes line ends \n.
func trimLines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
