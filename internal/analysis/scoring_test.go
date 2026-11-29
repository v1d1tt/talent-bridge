package analysis_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/v1d1tt/talent-bridge/internal/auth"
	"github.com/v1d1tt/talent-bridge/internal/pose"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
	"github.com/v1d1tt/talent-bridge/internal/store"
)

// The three side-on fast bowling references, exported from the database
// for the scoring tests (cmd/export-references).
var refFiles = []struct{ file, player string }{
	{"e204d325-98ee-436c-83c5-f0e72c6ad9cc.tbp", "Bhuvneshwar Kumar"},
	{"e55e2255-aed1-4929-8eb6-32a0cf1ffccc.tbp", "Hardik Pandya"},
	{"c33e4c60-1a43-4818-a254-418168be79e9.tbp", "Andrew Tye"},
}

func refSeq(t *testing.T, file string) pose.Sequence {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "scoring", "testdata", "refs", "fast_bowling-side_on", file))
	if err != nil {
		t.Fatal(err)
	}
	s, err := pose.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// openFastBowlingGate adds the three references as the admin. The server
// reruns the leave-one-pro-out test after each, and the gate opens.
func (w *world) openFastBowlingGate(t *testing.T) {
	t.Helper()
	c, me := w.As(t, auth.RoleAdmin)
	for _, r := range refFiles {
		body := map[string]any{"shot": "fast_bowling", "view": "side_on", "player": r.player, "handedness": "right",
			"source": "test fixture", "pose_sequence": refSeq(t, r.file)}
		res := w.Do(t, c, http.MethodPost, "/api/admin/references", mustJSON(t, body), me.CSRFToken)
		if res.StatusCode != http.StatusCreated {
			b, _ := io.ReadAll(res.Body)
			t.Fatalf("add reference = %d %s", res.StatusCode, b)
		}
	}
}

type scored struct {
	result
	Status     string `json:"status"`
	Shot       struct{ Code, Name string }
	View       string `json:"view"`
	Handedness string `json:"handedness"`
	Phases     *scoring.Phases
	Closest    *struct {
		ID     string  `json:"id"`
		Player string  `json:"player"`
		Cost   float64 `json:"cost"`
	} `json:"closest"`
	Sheet  []scoring.Mark  `json:"sheet"`
	Faults []scoring.Fault `json:"faults"`
	Plate  []scoring.Plate `json:"plate"`
}

// A fast bowling side-on clip is scored when it is saved: on the server,
// against the reference set in the database, and the key frames asked for
// are the frames of the three phases.
func TestFastBowlingIsScoredOnSave(t *testing.T) {
	w := newWorld(t, true)
	w.openFastBowlingGate(t)
	c, me := w.As(t, auth.RoleAthlete)

	seq := refSeq(t, refFiles[1].file) // Hardik Pandya's own action
	b := body{Shot: "fast_bowling", Handedness: "right", PoseSequence: seq,
		KeyFrames: []any{map[string]int{"frame_index": 1}, map[string]int{"frame_index": 2}}}
	res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, b), me.CSRFToken)
	if res.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(res.Body)
		t.Fatalf("POST = %d %s", res.StatusCode, raw)
	}
	cr := decode[created](t, res)

	// What the scoring package says for the same clip and the same set.
	set, err := w.refs.Set(context.Background(), "fast_bowling", "side_on")
	if err != nil {
		t.Fatal(err)
	}
	want, err := scoring.FastBowling(seq, scoring.Right, set)
	if err != nil {
		t.Fatal(err)
	}
	if len(cr.KeyFrames) != 3 {
		t.Fatalf("%d key frames, want one per phase", len(cr.KeyFrames))
	}
	for i, ph := range scoring.PhaseNames {
		if cr.KeyFrames[i].FrameIndex != want.Phases.Frame(ph) {
			t.Errorf("key frame %d at %d, want %s at %d", i, cr.KeyFrames[i].FrameIndex, ph, want.Phases.Frame(ph))
		}
	}

	got := decode[scored](t, w.Do(t, c, http.MethodGet, "/api/analyses/"+cr.ID, "", ""))
	if got.Status != "scored" || got.Score == nil || *got.Score != want.Score {
		t.Fatalf("status %q score %v, want scored %d", got.Status, got.Score, want.Score)
	}
	if got.Closest == nil || got.Closest.Player != "Hardik Pandya" || got.Closest.Cost != 0 {
		t.Errorf("closest = %+v, want Hardik Pandya at cost 0 (his own reference)", got.Closest)
	}
	if got.View != "side_on" || got.Handedness != "right" || got.Shot.Code != "fast_bowling" || got.Phases == nil || *got.Phases != want.Phases {
		t.Errorf("view %q hand %q shot %q phases %v", got.View, got.Handedness, got.Shot.Code, got.Phases)
	}
	if len(got.Sheet) != len(scoring.Cells) || len(got.Plate) != 3 {
		t.Errorf("sheet %d cells, plate %d phases", len(got.Sheet), len(got.Plate))
	}
}

// The score is computed only on the server: a request that tries to send
// a score (or faults, or a closest pro) is refused, and nothing is saved.
func TestTheServerIgnoresAClientScore(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	count := func() int64 {
		var uid pgtype.UUID
		if err := uid.Scan(me.User.ID); err != nil {
			t.Fatal(err)
		}
		n, err := w.DB.Queries.CountAnalysesSince(context.Background(), store.CountAnalysesSinceParams{
			UserID: uid, CreatedAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true}})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, extra := range []string{`"score":100`, `"faults":[]`, `"closest_reference_id":"00000000-0000-0000-0000-000000000000"`, `"metrics":{}`} {
		raw := mustJSON(t, goodBody())
		raw = raw[:len(raw)-1] + "," + extra + "}"
		res := w.Do(t, c, http.MethodPost, "/api/analyses", raw, me.CSRFToken)
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("body with %s = %d, want 400", extra, res.StatusCode)
		}
	}
	if n := count(); n != 0 {
		t.Fatalf("%d analyses saved, want 0", n)
	}
	// The same body without the extra field is saved, with no score: a pull
	// shot has no scorer yet.
	res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody()), me.CSRFToken)
	cr := decode[created](t, res)
	got := decode[scored](t, w.Do(t, c, http.MethodGet, "/api/analyses/"+cr.ID, "", ""))
	if got.Score != nil || got.Status != "not_scored" {
		t.Fatalf("pull shot: status %q score %v, want not_scored and null", got.Status, got.Score)
	}
}

// An unclear camera angle is refused before anything is stored, with the
// reason and how to film again.
func TestUnclearViewIsRefused(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	b := goodBody()
	fr := frames(60)
	for _, f := range fr { // shoulders 80 px and hips 70 px wide, torso 100 px: 0.75 torsos
		f[11][0], f[12][0], f[11][1], f[12][1] = 0.5+40.0/1280, 0.5-40.0/1280, 300.0/720, 300.0/720
		f[23][0], f[24][0], f[23][1], f[24][1] = 0.5+35.0/1280, 0.5-35.0/1280, 400.0/720, 400.0/720
	}
	b.PoseSequence = map[string]any{"fps": 30, "width": 1280, "height": 720, "frames": fr}
	res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, b), me.CSRFToken)
	if res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unclear view = %d, want 422", res.StatusCode)
	}
	if e := decode[map[string]string](t, res); e["error"] != "unclear_view" || e["message"] == "" {
		t.Fatalf("error = %v, want unclear_view with a message", e)
	}
}

func TestShotAndHandednessAreChecked(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	for name, edit := range map[string]func(*body){
		"unknown shot":   func(b *body) { b.Shot = "doosra" },
		"no shot":        func(b *body) { b.Shot = "" },
		"bad handedness": func(b *body) { b.Handedness = "both" },
	} {
		b := goodBody()
		edit(&b)
		if res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, b), me.CSRFToken); res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d, want 422", name, res.StatusCode)
		}
	}
}

// The shot list tells the page which shot + views are scored.
func TestShotListMarksScoredViews(t *testing.T) {
	w := newWorld(t, false)
	w.openFastBowlingGate(t)
	c, _ := w.As(t, auth.RoleAthlete)
	res := w.Do(t, c, http.MethodGet, "/api/shots", "", "")
	shots := decode[[]struct {
		Code   string          `json:"code"`
		Scored map[string]bool `json:"scored"`
	}](t, res)
	if len(shots) != 15 {
		t.Fatalf("%d shots, want 15", len(shots))
	}
	for _, s := range shots {
		want := s.Code == "fast_bowling"
		if s.Scored["side_on"] != want || s.Scored["front_on"] {
			t.Errorf("%s scored = %v", s.Code, s.Scored)
		}
	}
}
