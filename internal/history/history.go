// Package history serves the athlete's own history: the earlier pages of
// the book (docs/design/ui-direction.md). It only reads: sessions are saved
// and scored by internal/analysis.
//
//	GET /api/history                               athlete: the shots they have sessions of
//	GET /api/history/sessions?shot=&before=&limit= athlete: one page of their sessions of a shot, newest first
//	GET /api/history/trend?shot=                   athlete: their scores of a shot, oldest first (the trend chart)
//	GET /api/history/compare?a=&b=                 athlete: two of their scored sessions, cell by cell, with deltas
//
// No route takes a user id. Every query is scoped to the signed-in
// athlete, so another athlete's session id finds nothing (404).
package history

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/database"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// Page sizes and the trend cap.
const (
	DefaultLimit = 20  // sessions per page
	MaxLimit     = 50  //
	TrendCap     = 200 // newest scored sessions on the trend chart
)

// Service reads the history from the database.
type Service struct{ db *database.DB }

// New returns the service.
func New(db *database.DB) *Service { return &Service{db: db} }

// Disabled answers 503 on every route: the server has no database.
func Disabled() *Service { return &Service{} }

type shotJSON struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type shotSummaryJSON struct {
	shotJSON
	Sessions int       `json:"sessions"`
	Scored   int       `json:"scored"`
	LastAt   time.Time `json:"last_at"`
}

// Shots serves GET /api/history: the shots the athlete has sessions of.
// An empty list is a new athlete (the "first innings" page). Unfiled counts
// the sessions saved before sessions had a shot (slice 3); they have no page.
func (s *Service) Shots(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.athlete(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Queries.HistoryShots(r.Context(), uid)
	if err != nil {
		s.internal(w, r, "list shots", err)
		return
	}
	unfiled, err := s.db.Queries.HistoryUnfiled(r.Context(), uid)
	if err != nil {
		s.internal(w, r, "count unfiled", err)
		return
	}
	out := make([]shotSummaryJSON, 0, len(rows))
	for _, row := range rows {
		out = append(out, shotSummaryJSON{shotJSON{row.Code, row.Name}, int(row.Sessions), int(row.Scored), row.LastAt.Time.UTC()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"shots": out, "unfiled": unfiled})
}

type closestJSON struct {
	Player string `json:"player"`
}

type sessionJSON struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	View      *string   `json:"view"`
	// Status is "scored", or "not_scored" when the shot + view had no open
	// gate when it was saved (not enough pro references yet).
	Status     string         `json:"status"`
	Score      *int           `json:"score"`
	Closest    *closestJSON   `json:"closest"`
	TopFault   *scoring.Fault `json:"top_fault"` // the biggest fault; null when none or not scored
	FaultCount int            `json:"fault_count"`
}

// Sessions serves GET /api/history/sessions?shot=: one page of the athlete's
// sessions of the shot, newest first. `next` is the cursor of the next page
// (pass it as ?before=), or null on the last page.
func (s *Service) Sessions(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.athlete(w, r)
	if !ok {
		return
	}
	shot, ok := s.shot(w, r)
	if !ok {
		return
	}
	limit := DefaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxLimit {
			writeError(w, http.StatusBadRequest, "bad_limit", fmt.Sprintf("limit is a whole number from 1 to %d.", MaxLimit))
			return
		}
		limit = n
	}
	params := store.HistorySessionsParams{UserID: uid, ShotID: pgtype.Int2{Int16: shot.ID, Valid: true}, RowLimit: int32(limit + 1)}
	if v := r.URL.Query().Get("before"); v != "" {
		at, id, err := decodeCursor(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_cursor", "before is not a cursor this server gave out.")
			return
		}
		params.BeforeAt, params.BeforeID = pgtype.Timestamptz{Time: at, Valid: true}, id
	}
	rows, err := s.db.Queries.HistorySessions(r.Context(), params)
	if err != nil {
		s.internal(w, r, "list sessions", err)
		return
	}
	var next *string
	if len(rows) > limit { // one row more than the page: there is a next page
		rows = rows[:limit]
		c := encodeCursor(rows[limit-1].CreatedAt.Time, rows[limit-1].ID)
		next = &c
	}
	out := make([]sessionJSON, 0, len(rows))
	for _, row := range rows {
		sj, err := session(row)
		if err != nil {
			s.internal(w, r, "decode fault", err)
			return
		}
		out = append(out, sj)
	}
	writeJSON(w, http.StatusOK, map[string]any{"shot": shotJSON{shot.Code, shot.Name}, "sessions": out, "next": next})
}

func session(row store.HistorySessionsRow) (sessionJSON, error) {
	sj := sessionJSON{ID: row.ID.String(), CreatedAt: row.CreatedAt.Time.UTC(), Status: "not_scored", FaultCount: int(row.FaultCount)}
	if row.View.Valid {
		v := string(row.View.ClipView)
		sj.View = &v
	}
	if !row.Score.Valid {
		return sj, nil
	}
	score := int(row.Score.Int16)
	sj.Status, sj.Score = "scored", &score
	sj.Closest = &closestJSON{Player: closestPlayer(row.ClosestReferenceID, row.ClosestPlayer)}
	if len(row.TopFault) > 0 {
		sj.TopFault = new(scoring.Fault)
		if err := json.Unmarshal(row.TopFault, sj.TopFault); err != nil {
			return sj, err
		}
	}
	return sj, nil
}

// closestPlayer names the closest pro of a scored session. The reference
// may have been removed since (the column is set to NULL).
func closestPlayer(id pgtype.UUID, player pgtype.Text) string {
	if !id.Valid || player.String == "" {
		return "a removed reference"
	}
	return player.String
}

type pointJSON struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	View      string    `json:"view"`
	Score     int       `json:"score"`
}

// Trend serves GET /api/history/trend?shot=: the athlete's scored
// sessions of the shot, oldest first, at most TrendCap of the newest.
// Capped is true when older scored sessions were left out.
func (s *Service) Trend(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.athlete(w, r)
	if !ok {
		return
	}
	shot, ok := s.shot(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Queries.HistoryTrend(r.Context(), store.HistoryTrendParams{
		UserID: uid, ShotID: pgtype.Int2{Int16: shot.ID, Valid: true}, Limit: TrendCap + 1,
	})
	if err != nil {
		s.internal(w, r, "list trend", err)
		return
	}
	capped := len(rows) > TrendCap
	if capped {
		rows = rows[:TrendCap]
	}
	points := make([]pointJSON, 0, len(rows))
	for _, row := range slices.Backward(rows) { // the query reads newest first
		points = append(points, pointJSON{row.ID.String(), row.CreatedAt.Time.UTC(), string(row.View.ClipView), int(row.Score)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"shot": shotJSON{shot.Code, shot.Name}, "points": points, "capped": capped})
}

type sideJSON struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Score     int       `json:"score"`
	Closest   string    `json:"closest"`
}

// Change says how a cell moved from the older session to the newer one,
// measured as the distance outside the pros' range: "closer" (to the
// pros), "further", or "same" (equal at the precision the sheet shows,
// including both inside the range).
type Change string

// The changes of a compared cell.
const (
	Closer  Change = "closer"
	Further Change = "further"
	Same    Change = "same"
)

type compareCellJSON struct {
	Phase  string        `json:"phase"`
	Metric string        `json:"metric"`
	A      *scoring.Mark `json:"a"` // null: not in that session's sheet
	B      *scoring.Mark `json:"b"`
	// Delta is B's value minus A's (newer minus older), null when either
	// cell was not seen. Change is null then too, or when a cell has no
	// pro range to measure against.
	Delta  *float64 `json:"delta"`
	Change *Change  `json:"change"`
}

// Compare serves GET /api/history/compare?a=&b=: two of the athlete's
// scored sessions of the same shot and view, side by side. The older
// session is always A, so every delta reads "since then".
func (s *Service) Compare(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.athlete(w, r)
	if !ok {
		return
	}
	a, okA := parseUUID(r.URL.Query().Get("a"))
	b, okB := parseUUID(r.URL.Query().Get("b"))
	if !okA || !okB {
		writeError(w, http.StatusBadRequest, "bad_id", "Pass two session ids: ?a=…&b=…")
		return
	}
	if a == b {
		writeError(w, http.StatusBadRequest, "same_session", "Pick two different sessions.")
		return
	}
	rows, err := s.db.Queries.HistoryCompare(r.Context(), store.HistoryCompareParams{UserID: uid, Ids: []pgtype.UUID{a, b}})
	if err != nil {
		s.internal(w, r, "compare", err)
		return
	}
	if len(rows) != 2 { // a missing id and someone else's id look the same
		writeError(w, http.StatusNotFound, "not_found", "")
		return
	}
	slices.SortFunc(rows, func(x, y store.HistoryCompareRow) int {
		if c := x.CreatedAt.Time.Compare(y.CreatedAt.Time); c != 0 {
			return c
		}
		return strings.Compare(x.ID.String(), y.ID.String())
	})
	older, newer := rows[0], rows[1]
	if !older.Score.Valid || !newer.Score.Valid {
		writeError(w, http.StatusUnprocessableEntity, "not_scored", "Only scored sessions can be compared.")
		return
	}
	if older.ShotCode != newer.ShotCode || older.View != newer.View {
		writeError(w, http.StatusUnprocessableEntity, "not_comparable", "Compare two sessions of the same shot and view.")
		return
	}
	sheetA, errA := sheet(older.Metrics)
	sheetB, errB := sheet(newer.Metrics)
	if err := errors.Join(errA, errB); err != nil {
		s.internal(w, r, "decode sheet", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"shot":        shotJSON{older.ShotCode.String, older.ShotName.String},
		"view":        string(older.View.ClipView),
		"a":           side(older),
		"b":           side(newer),
		"score_delta": int(newer.Score.Int16) - int(older.Score.Int16),
		"cells":       CompareSheets(sheetA, sheetB),
	})
}

func side(row store.HistoryCompareRow) sideJSON {
	return sideJSON{row.ID.String(), row.CreatedAt.Time.UTC(), int(row.Score.Int16), closestPlayer(row.ClosestReferenceID, row.ClosestPlayer)}
}

// sheet reads the sheet out of a stored metrics column (analysis.sheetJSON).
func sheet(metrics []byte) ([]scoring.Mark, error) {
	var m struct {
		Sheet []scoring.Mark `json:"sheet"`
	}
	err := json.Unmarshal(metrics, &m)
	return m.Sheet, err
}

// CompareSheets lines up two sheets cell by cell, in sheet order (phases
// in time order, then metrics in column order, scoring.MetricNames), and
// marks each delta. A cell in neither sheet is left out.
func CompareSheets(a, b []scoring.Mark) []compareCellJSON {
	type key struct{ Phase, Metric string }
	var cells []key
	for _, m := range slices.Concat(a, b) {
		if k := (key{m.Phase, m.Metric}); !slices.Contains(cells, k) {
			cells = append(cells, k)
		}
	}
	at := func(list []string, v string) int { return slices.Index(list, v) }
	phase := func(p string) int { return max(at(scoring.BowlingPhases, p), at(scoring.BattingPhases, p)) }
	slices.SortStableFunc(cells, func(x, y key) int {
		if d := phase(x.Phase) - phase(y.Phase); d != 0 {
			return d
		}
		return at(scoring.MetricNames, x.Metric) - at(scoring.MetricNames, y.Metric)
	})
	find := func(sheet []scoring.Mark, c key) *scoring.Mark {
		for i := range sheet {
			if sheet[i].Phase == c.Phase && sheet[i].Metric == c.Metric {
				return &sheet[i]
			}
		}
		return nil
	}
	out := []compareCellJSON{}
	for _, c := range cells {
		ma, mb := find(a, c), find(b, c)
		if ma == nil && mb == nil {
			continue
		}
		cell := compareCellJSON{Phase: c.Phase, Metric: c.Metric, A: ma, B: mb}
		if ma != nil && mb != nil && ma.Seen && mb.Seen {
			d := shown(c.Metric, mb.Value.Value) - shown(c.Metric, ma.Value.Value)
			d = math.Round(d*10) / 10
			cell.Delta = &d
			if ma.Ranged && mb.Ranged {
				ch := change(c.Metric, *ma, *mb)
				cell.Change = &ch
			}
		}
		out = append(out, cell)
	}
	return out
}

// change compares how far each value is outside its own pros' range (each
// session keeps the range it was scored against), at the precision the
// sheet prints: whole degrees, or 0.1 torso lengths for stride.
func change(metric string, a, b scoring.Mark) Change {
	offA := outside(shown(metric, a.Value.Value), shown(metric, a.Lo), shown(metric, a.Hi))
	offB := outside(shown(metric, b.Value.Value), shown(metric, b.Lo), shown(metric, b.Hi))
	switch {
	case math.Abs(offB-offA) < 1e-9:
		return Same
	case offB < offA:
		return Closer
	default:
		return Further
	}
}

// outside is how far v is outside [lo, hi]; 0 inside.
func outside(v, lo, hi float64) float64 { return max(lo-v, v-hi, 0) }

// shown rounds a value the way the sheet prints it (web/src/result/sheet.ts).
func shown(metric string, v float64) float64 {
	if scoring.IsLength(metric) {
		return math.Round(v*10) / 10
	}
	return math.Round(v)
}

// athlete returns the signed-in athlete's id, or answers 503 (no database).
// The route's access rule has already checked the role.
func (s *Service) athlete(w http.ResponseWriter, r *http.Request) (pgtype.UUID, bool) {
	if s.db == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "")
		return pgtype.UUID{}, false
	}
	sess, _ := auth.SessionFrom(r.Context())
	uid, ok := parseUUID(sess.User.ID)
	if !ok {
		writeError(w, http.StatusInternalServerError, "internal", "")
	}
	return uid, ok
}

// shot loads the shot named by ?shot=. An unknown code answers 404.
func (s *Service) shot(w http.ResponseWriter, r *http.Request) (store.Shot, bool) {
	shot, err := s.db.Queries.GetShotByCode(r.Context(), r.URL.Query().Get("shot"))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "unknown_shot", "No such shot.")
		return shot, false
	}
	if err != nil {
		s.internal(w, r, "get shot", err)
		return shot, false
	}
	return shot, true
}

// A cursor is the (created_at, id) of the last session of a page, as
// "<unix microseconds>.<uuid>" in base64url. Postgres keeps microseconds,
// so the time survives the round trip exactly.
func encodeCursor(at time.Time, id pgtype.UUID) string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, "%d.%s", at.UnixMicro(), id.String()))
}

func decodeCursor(c string) (time.Time, pgtype.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, pgtype.UUID{}, err
	}
	micros, idText, found := strings.Cut(string(raw), ".")
	n, err := strconv.ParseInt(micros, 10, 64)
	id, ok := parseUUID(idText)
	if !found || err != nil || !ok {
		return time.Time{}, pgtype.UUID{}, errors.New("bad cursor")
	}
	return time.UnixMicro(n), id, nil
}

func (s *Service) internal(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, context.Canceled) {
		return // the browser went away
	}
	slog.ErrorContext(r.Context(), "history: "+what, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "")
}

func parseUUID(s string) (pgtype.UUID, bool) {
	var u pgtype.UUID
	if len(s) != 36 || u.Scan(s) != nil {
		return u, false
	}
	return u, true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, reason, message string) {
	body := map[string]string{"error": reason}
	if message != "" {
		body["message"] = message
	}
	writeJSON(w, code, body)
}
