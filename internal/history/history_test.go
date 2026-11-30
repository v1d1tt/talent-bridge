package history_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/auth/authtest"
	"github.com/v1d1tt/talent-bridge/internal/history"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
	"github.com/v1d1tt/talent-bridge/internal/server"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

type upProbe struct{}

func (upProbe) Probe(context.Context) (int64, error) { return 1, nil }

// world is the app with a database and the fake Google. Sessions are
// written straight into the database (save), so the tests control every
// score and sheet; internal/analysis tests how real sessions are scored.
type world struct {
	*authtest.Env
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := &world{}
	// The history service needs the database, which authtest.New opens, so
	// the app's handler is built at its first request.
	var once sync.Once
	var app http.Handler
	w.Env = authtest.New(t, func(s *auth.Service) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			once.Do(func() {
				app = server.New(server.Config{StaticDir: dir, Probe: upProbe{}, Version: "test", Auth: s, History: history.New(w.DB)})
			})
			app.ServeHTTP(rw, r)
		})
	})
	return w
}

type athlete struct {
	c  *http.Client
	id pgtype.UUID
}

func (w *world) athlete(t *testing.T) athlete {
	t.Helper()
	c, me := w.As(t, auth.RoleAthlete)
	var id pgtype.UUID
	if err := id.Scan(me.User.ID); err != nil {
		t.Fatal(err)
	}
	return athlete{c, id}
}

// session is one stored analysis. A nil score is an unscored session.
type session struct {
	shot   string
	view   store.ClipView
	score  *int
	sheet  []scoring.Mark
	faults []scoring.Fault
}

func (w *world) save(t *testing.T, owner pgtype.UUID, s session) string {
	t.Helper()
	ctx := context.Background()
	shot, err := w.DB.Queries.GetShotByCode(ctx, s.shot)
	if err != nil {
		t.Fatal(err)
	}
	p := store.CreateAnalysisParams{
		UserID: owner, Fps: 30, FrameCount: 60, PoseSequence: []byte("not read by the history"),
		ShotID:     pgtype.Int2{Int16: shot.ID, Valid: true},
		Handedness: store.NullHandedness{Handedness: store.HandednessRight, Valid: true},
		View:       store.NullClipView{ClipView: s.view, Valid: true},
	}
	if s.score != nil {
		p.Score = pgtype.Int2{Int16: int16(*s.score), Valid: true}
		p.Metrics = mustJSON(t, map[string]any{"sheet": s.sheet, "matches": []any{}, "plate": []any{}})
		faults := s.faults
		if faults == nil {
			faults = []scoring.Fault{}
		}
		p.Faults = mustJSON(t, faults)
		p.Phases = mustJSON(t, scoring.Phases{scoring.BackFootContact: 10, scoring.FrontFootContact: 20, scoring.ReleasePhase: 30})
		p.DtwDistance = pgtype.Float4{Float32: 12, Valid: true}
	}
	row, err := w.DB.Queries.CreateAnalysis(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	return row.ID.String()
}

func scored(n int) session {
	return session{shot: "fast_bowling", view: store.ClipViewSideOn, score: &n, sheet: []scoring.Mark{}}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// get calls path and decodes the answer into out, checking the status.
func (w *world) get(t *testing.T, c *http.Client, path string, want int, out any) {
	t.Helper()
	res := w.Do(t, c, http.MethodGet, path, "", "")
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		t.Fatalf("GET %s = %d %s, want %d", path, res.StatusCode, b, want)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatalf("GET %s: %v in %s", path, err, b)
		}
	}
}

type shotsAnswer struct {
	Shots []struct {
		Code     string    `json:"code"`
		Name     string    `json:"name"`
		Sessions int       `json:"sessions"`
		Scored   int       `json:"scored"`
		LastAt   time.Time `json:"last_at"`
	} `json:"shots"`
	Unfiled int `json:"unfiled"`
}

type pageAnswer struct {
	Shot     struct{ Code, Name string } `json:"shot"`
	Sessions []struct {
		ID       string `json:"id"`
		View     string `json:"view"`
		Status   string `json:"status"`
		Score    *int   `json:"score"`
		Closest  *struct{ Player string }
		TopFault *scoring.Fault `json:"top_fault"`
		Faults   int            `json:"fault_count"`
	} `json:"sessions"`
	Next *string `json:"next"`
}

type trendAnswer struct {
	Points []struct {
		ID    string `json:"id"`
		View  string `json:"view"`
		Score int    `json:"score"`
	} `json:"points"`
	Capped bool `json:"capped"`
}

// A new athlete has an empty book: no shots, no sessions, no trend.
func TestFirstInnings(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)

	var shots shotsAnswer
	w.get(t, a.c, "/api/history", http.StatusOK, &shots)
	if len(shots.Shots) != 0 || shots.Unfiled != 0 {
		t.Errorf("shots = %+v, want none", shots)
	}
	var page pageAnswer
	w.get(t, a.c, "/api/history/sessions?shot=fast_bowling", http.StatusOK, &page)
	if len(page.Sessions) != 0 || page.Next != nil || page.Shot.Code != "fast_bowling" {
		t.Errorf("page = %+v, want the shot and no sessions", page)
	}
	var trend trendAnswer
	w.get(t, a.c, "/api/history/trend?shot=fast_bowling", http.StatusOK, &trend)
	if trend.Points == nil || len(trend.Points) != 0 {
		t.Errorf("trend = %+v, want an empty list (not null)", trend)
	}
}

// One session: one row, one point, and the shot in the index.
func TestOneSession(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	s := scored(41)
	s.faults = []scoring.Fault{{Phase: "release", Metric: "front_knee", Value: 140, Lo: 158, Hi: 170, Size: 1.8, Weight: 1.5}}
	id := w.save(t, a.id, s)

	var shots shotsAnswer
	w.get(t, a.c, "/api/history", http.StatusOK, &shots)
	if len(shots.Shots) != 1 || shots.Shots[0].Code != "fast_bowling" || shots.Shots[0].Sessions != 1 || shots.Shots[0].Scored != 1 {
		t.Fatalf("shots = %+v, want fast_bowling with 1 scored session", shots)
	}
	var page pageAnswer
	w.get(t, a.c, "/api/history/sessions?shot=fast_bowling", http.StatusOK, &page)
	if len(page.Sessions) != 1 || page.Next != nil {
		t.Fatalf("page = %+v, want one session and no next page", page)
	}
	got := page.Sessions[0]
	if got.ID != id || got.Status != "scored" || got.Score == nil || *got.Score != 41 || got.View != "side_on" {
		t.Errorf("session = %+v", got)
	}
	if got.TopFault == nil || got.TopFault.Metric != "front_knee" || got.TopFault.Phase != "release" || got.Faults != 1 {
		t.Errorf("top fault = %+v (%d faults), want front knee at release", got.TopFault, got.Faults)
	}
	if got.Closest == nil || got.Closest.Player != "a removed reference" {
		t.Errorf("closest = %+v, want the removed-reference wording (no reference id stored)", got.Closest)
	}
	var trend trendAnswer
	w.get(t, a.c, "/api/history/trend?shot=fast_bowling", http.StatusOK, &trend)
	if len(trend.Points) != 1 || trend.Points[0].ID != id || trend.Points[0].Score != 41 {
		t.Errorf("trend = %+v, want the one point", trend)
	}
}

// Only the owner reads a history: another athlete sees an empty book and
// cannot compare the owner's sessions; coaches and admins are refused.
func TestOnlyTheOwnerSeesTheirHistory(t *testing.T) {
	w := newWorld(t)
	owner := w.athlete(t)
	x := w.save(t, owner.id, scored(30))
	y := w.save(t, owner.id, scored(50))
	other := w.athlete(t)

	var shots shotsAnswer
	w.get(t, other.c, "/api/history", http.StatusOK, &shots)
	if len(shots.Shots) != 0 {
		t.Errorf("another athlete's index = %+v, want none", shots)
	}
	var page pageAnswer
	w.get(t, other.c, "/api/history/sessions?shot=fast_bowling", http.StatusOK, &page)
	if len(page.Sessions) != 0 {
		t.Errorf("another athlete's page = %+v, want none", page)
	}
	var trend trendAnswer
	w.get(t, other.c, "/api/history/trend?shot=fast_bowling", http.StatusOK, &trend)
	if len(trend.Points) != 0 {
		t.Errorf("another athlete's trend = %+v, want none", trend)
	}
	w.get(t, other.c, "/api/history/compare?a="+x+"&b="+y, http.StatusNotFound, nil)
	// One of their own and one of the owner's is still not found.
	mine := w.save(t, other.id, scored(70))
	w.get(t, other.c, "/api/history/compare?a="+mine+"&b="+y, http.StatusNotFound, nil)
	// The owner can.
	w.get(t, owner.c, "/api/history/compare?a="+x+"&b="+y, http.StatusOK, nil)

	for _, role := range []auth.Role{auth.RoleCoach, auth.RoleAdmin} {
		c, _ := w.As(t, role)
		for _, p := range []string{"/api/history", "/api/history/sessions?shot=fast_bowling", "/api/history/trend?shot=fast_bowling", "/api/history/compare?a=" + x + "&b=" + y} {
			w.get(t, c, p, http.StatusForbidden, nil)
		}
	}
	w.get(t, w.Client(t), "/api/history", http.StatusUnauthorized, nil)
}

// Pages are newest first, do not overlap, and end with next = null.
func TestPaging(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	var want []string // newest first
	for i := range 7 {
		want = append([]string{w.save(t, a.id, scored(10*i))}, want...)
	}
	w.save(t, a.id, session{shot: "pull", view: store.ClipViewSideOn}) // another shot: not on this page

	var got []string
	path := "/api/history/sessions?shot=fast_bowling&limit=3"
	for pages := 0; ; pages++ {
		if pages > 3 {
			t.Fatal("more pages than sessions")
		}
		var page pageAnswer
		w.get(t, a.c, path, http.StatusOK, &page)
		for _, s := range page.Sessions {
			got = append(got, s.ID)
		}
		if page.Next == nil {
			if len(page.Sessions) != 1 {
				t.Errorf("last page has %d sessions, want 1", len(page.Sessions))
			}
			break
		}
		if len(page.Sessions) != 3 {
			t.Errorf("page has %d sessions, want 3", len(page.Sessions))
		}
		path = "/api/history/sessions?shot=fast_bowling&limit=3&before=" + *page.Next
	}
	if len(got) != len(want) {
		t.Fatalf("got %d sessions, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("session %d = %s, want %s (newest first)", i, got[i], want[i])
		}
	}

	// Exactly one page of sessions: no next page.
	var page pageAnswer
	w.get(t, a.c, "/api/history/sessions?shot=fast_bowling&limit=7", http.StatusOK, &page)
	if len(page.Sessions) != 7 || page.Next != nil {
		t.Errorf("limit 7 of 7 = %d sessions, next %v; want 7 and no next", len(page.Sessions), page.Next)
	}
	// The trend is oldest first.
	var trend trendAnswer
	w.get(t, a.c, "/api/history/trend?shot=fast_bowling", http.StatusOK, &trend)
	if len(trend.Points) != 7 || trend.Points[0].ID != want[6] || trend.Points[6].ID != want[0] {
		t.Errorf("trend order wrong: %+v", trend.Points)
	}

	for _, p := range []string{"?limit=0", "?limit=51", "?limit=x", "?before=not-a-cursor", "?before=MTIzLm5vdC1hLXV1aWQ"} {
		res := w.Do(t, a.c, http.MethodGet, "/api/history/sessions?shot=fast_bowling&"+p[1:], "", "")
		_ = res.Body.Close()
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", p, res.StatusCode)
		}
	}
	w.get(t, a.c, "/api/history/sessions?shot=no_such_shot", http.StatusNotFound, nil)
	w.get(t, a.c, "/api/history/trend?shot=no_such_shot", http.StatusNotFound, nil)
}

// An unscored session is listed (no score yet) but is not a trend point.
func TestUnscoredSessionIsListedNotPlotted(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	w.save(t, a.id, scored(60))
	w.save(t, a.id, session{shot: "fast_bowling", view: store.ClipViewFrontOn})

	var page pageAnswer
	w.get(t, a.c, "/api/history/sessions?shot=fast_bowling", http.StatusOK, &page)
	if len(page.Sessions) != 2 || page.Sessions[0].Status != "not_scored" || page.Sessions[0].Score != nil || page.Sessions[0].Closest != nil {
		t.Fatalf("page = %+v, want the unscored session first with no score", page)
	}
	var trend trendAnswer
	w.get(t, a.c, "/api/history/trend?shot=fast_bowling", http.StatusOK, &trend)
	if len(trend.Points) != 1 || trend.Points[0].Score != 60 {
		t.Errorf("trend = %+v, want only the scored session", trend)
	}
	var shots shotsAnswer
	w.get(t, a.c, "/api/history", http.StatusOK, &shots)
	if shots.Shots[0].Sessions != 2 || shots.Shots[0].Scored != 1 {
		t.Errorf("index = %+v, want 2 sessions, 1 scored", shots)
	}
}

func mark(phase, metric string, v, lo, hi float64, seen, fault bool) scoring.Mark {
	return scoring.Mark{Value: scoring.Value{Phase: phase, Metric: metric, Value: v, Seen: seen}, Ranged: true, Lo: lo, Hi: hi, Fault: fault}
}

func unranged(phase, metric string, v float64) scoring.Mark {
	return scoring.Mark{Value: scoring.Value{Phase: phase, Metric: metric, Value: v, Seen: true}}
}

type compareAnswer struct {
	View string `json:"view"`
	A, B struct {
		ID    string
		Score int
	}
	ScoreDelta int `json:"score_delta"`
	Cells      []struct {
		Phase, Metric string
		A, B          *scoring.Mark
		Delta         *float64
		Change        *string
	} `json:"cells"`
}

// Compare lines the two sheets up cell by cell, older first, and marks
// each delta against the pros' range.
func TestCompareMarksTheDeltas(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	old := scored(40)
	old.sheet = []scoring.Mark{
		mark("release", "front_knee", 140.4, 158, 170, true, true),               // a fault
		mark("release", "bowling_elbow", 175, 170, 180, true, false),             // inside
		mark("release", "trunk_lean", 20, 25, 35, true, false),                   // 5 below
		mark("front_foot_contact", "stride_length", 1.24, 1.3, 1.6, true, false), // shows as 1.2: 0.1 below
		mark("front_foot_contact", "front_knee", 0, 150, 170, false, false),      // not seen
		unranged("back_foot_contact", "trunk_lean", 12),                          // no pro has it measured
	}
	newer := scored(55)
	newer.sheet = []scoring.Mark{
		mark("release", "front_knee", 160.2, 158, 170, true, false), // now inside: closer
		mark("release", "bowling_elbow", 172, 170, 180, true, false),
		mark("release", "trunk_lean", 17, 25, 35, true, false), // 8 below: further
		mark("front_foot_contact", "stride_length", 1.21, 1.3, 1.6, true, false),
		mark("front_foot_contact", "front_knee", 165, 150, 170, true, false),
		unranged("back_foot_contact", "trunk_lean", 9),
	}
	idOld := w.save(t, a.id, old)
	idNew := w.save(t, a.id, newer)

	var got compareAnswer
	// Newer first in the query: the answer still puts the older one as A.
	w.get(t, a.c, "/api/history/compare?a="+idNew+"&b="+idOld, http.StatusOK, &got)
	if got.A.ID != idOld || got.B.ID != idNew || got.ScoreDelta != 15 || got.View != "side_on" {
		t.Fatalf("compare = %+v, want A = older, B = newer, score +15", got)
	}
	want := []struct {
		phase, metric string
		delta         *float64
		change        string
	}{
		// the sheets' order: back-foot contact, front-foot contact, release.
		{"back_foot_contact", "trunk_lean", ptr(-3.0), ""}, // a delta, but no range to judge it by
		{"front_foot_contact", "front_knee", nil, ""},
		{"front_foot_contact", "stride_length", ptr(0.0), "same"},
		{"release", "front_knee", ptr(20.0), "closer"},
		{"release", "bowling_elbow", ptr(-3.0), "same"},
		{"release", "trunk_lean", ptr(-3.0), "further"},
	}
	if len(got.Cells) != len(want) {
		t.Fatalf("got %d cells, want %d: %+v", len(got.Cells), len(want), got.Cells)
	}
	for i, wc := range want {
		c := got.Cells[i]
		if c.Phase != wc.phase || c.Metric != wc.metric {
			t.Errorf("cell %d = %s/%s, want %s/%s", i, c.Phase, c.Metric, wc.phase, wc.metric)
			continue
		}
		switch {
		case wc.delta == nil && (c.Delta != nil || c.Change != nil):
			t.Errorf("%s/%s: delta %v change %v, want none (not seen)", c.Phase, c.Metric, c.Delta, c.Change)
		case wc.delta != nil && wc.change == "" && (c.Delta == nil || *c.Delta != *wc.delta || c.Change != nil):
			t.Errorf("%s/%s: delta %v change %v, want %v and no change", c.Phase, c.Metric, deref(c.Delta), derefS(c.Change), *wc.delta)
		case wc.delta != nil && wc.change != "" && (c.Delta == nil || *c.Delta != *wc.delta || c.Change == nil || *c.Change != wc.change):
			t.Errorf("%s/%s: delta %v change %v, want %v %s", c.Phase, c.Metric, deref(c.Delta), derefS(c.Change), *wc.delta, wc.change)
		}
	}
}

func TestCompareRefusesWhatCannotBeCompared(t *testing.T) {
	w := newWorld(t)
	a := w.athlete(t)
	side := w.save(t, a.id, scored(40))
	side2 := w.save(t, a.id, scored(45))
	front := scored(50)
	front.view = store.ClipViewFrontOn
	frontID := w.save(t, a.id, front)
	unscored := w.save(t, a.id, session{shot: "fast_bowling", view: store.ClipViewSideOn})

	w.get(t, a.c, "/api/history/compare?a="+side+"&b="+frontID, http.StatusUnprocessableEntity, nil)
	w.get(t, a.c, "/api/history/compare?a="+side+"&b="+unscored, http.StatusUnprocessableEntity, nil)
	w.get(t, a.c, "/api/history/compare?a="+side+"&b="+side, http.StatusBadRequest, nil)
	w.get(t, a.c, "/api/history/compare?a="+side, http.StatusBadRequest, nil)
	w.get(t, a.c, "/api/history/compare?a=x&b="+side2, http.StatusBadRequest, nil)
	w.get(t, a.c, "/api/history/compare?a="+side+"&b="+side2, http.StatusOK, nil)
}

func ptr[T any](v T) *T { return &v }

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func derefS(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}
