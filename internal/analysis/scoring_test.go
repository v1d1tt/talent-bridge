package analysis_test

import (
	"context"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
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

// openFastBowlingGate adds the three references as the admin, unless the
// gate is open already (the test database is shared and kept between
// runs). The server reruns the leave-one-pro-out test after each, and the
// gate opens.
func (w *world) openFastBowlingGate(t *testing.T) {
	t.Helper()
	g, err := w.DB.Queries.GetShotGate(context.Background(), store.GetShotGateParams{Code: "fast_bowling", View: store.ClipViewSideOn})
	if err != nil {
		t.Fatal(err)
	}
	if g.Enabled {
		return
	}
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
	Sheet       []scoring.Mark  `json:"sheet"`
	Faults      []scoring.Fault `json:"faults"`
	Plate       []scoring.Plate `json:"plate"`
	PhaseNames  []string        `json:"phase_names"`
	MetricNames []string        `json:"metric_names"`
	Excluded    []struct {
		Player string  `json:"player"`
		Cost   float64 `json:"cost"`
	} `json:"excluded"`
	Detected *struct {
		Code       string   `json:"code"`
		Confidence *float64 `json:"confidence"`
	} `json:"detected"`
}

// analysesOf counts the analyses a user saved in the last hour.
func (w *world) analysesOf(t *testing.T, userID string) int64 {
	t.Helper()
	var uid pgtype.UUID
	if err := uid.Scan(userID); err != nil {
		t.Fatal(err)
	}
	n, err := w.DB.Queries.CountAnalysesSince(context.Background(), store.CountAnalysesSinceParams{
		UserID: uid, CreatedAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true}})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A fast bowling side-on clip is scored when it is saved: on the server,
// against the reference set in the database, and the key frames asked for
// are the frames of the three phases. The clip is Hardik Pandya's own
// reference: it is not compared with itself (ADR 0010).
func TestFastBowlingIsScoredOnSave(t *testing.T) {
	w := newWorld(t, true)
	c, me := w.As(t, auth.RoleAthlete)

	seq := refSeq(t, refFiles[1].file) // Hardik Pandya's own action
	b := body{Shot: "fast_bowling", Handedness: "right", PoseSequence: seq}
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
	want, err := scoring.Score(set, seq, scoring.Right)
	if err != nil {
		t.Fatal(err)
	}
	if len(cr.KeyFrames) != 3 {
		t.Fatalf("%d key frames, want one per phase", len(cr.KeyFrames))
	}
	for i, ph := range scoring.BowlingPhases {
		if cr.KeyFrames[i].FrameIndex != want.Phases.Frame(ph) {
			t.Errorf("key frame %d at %d, want %s at %d", i, cr.KeyFrames[i].FrameIndex, ph, want.Phases.Frame(ph))
		}
	}

	got := decode[scored](t, w.Do(t, c, http.MethodGet, "/api/analyses/"+cr.ID, "", ""))
	if got.Status != "scored" || got.Score == nil || *got.Score != want.Score || *got.Score == 100 {
		t.Fatalf("status %q score %v, want scored %d (not 100)", got.Status, got.Score, want.Score)
	}
	if got.Closest == nil || got.Closest.Player == "Hardik Pandya" || got.Closest.Cost == 0 {
		t.Errorf("closest = %+v, want another pro", got.Closest)
	}
	if len(got.Excluded) == 0 || got.Excluded[0].Player != "Hardik Pandya" {
		t.Errorf("excluded = %+v, want Hardik Pandya's own reference", got.Excluded)
	}
	if got.View != "side_on" || got.Handedness != "right" || got.Shot.Code != "fast_bowling" || got.Phases == nil || !maps.Equal(*got.Phases, want.Phases) {
		t.Errorf("view %q hand %q shot %q phases %v", got.View, got.Handedness, got.Shot.Code, got.Phases)
	}
	if len(got.Sheet) != len(scoring.BowlingSideOn) || len(got.Plate) != 3 {
		t.Errorf("sheet %d cells, plate %d phases", len(got.Sheet), len(got.Plate))
	}
	if !slices.Equal(got.PhaseNames, scoring.BowlingPhases) || !slices.Equal(got.MetricNames, scoring.Columns(scoring.BowlingSideOn)) {
		t.Errorf("phase names %v, metric names %v", got.PhaseNames, got.MetricNames)
	}
	if got.Detected == nil || got.Detected.Code != "fast_bowling" {
		t.Errorf("detected = %+v, want the server's own guess, fast_bowling", got.Detected)
	}
}

// The score is computed only on the server: a request that tries to send
// a score (or faults, or a closest pro) is refused, and nothing is saved.
func TestTheServerIgnoresAClientScore(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	for _, extra := range []string{`"score":100`, `"faults":[]`, `"closest_reference_id":"00000000-0000-0000-0000-000000000000"`, `"metrics":{}`} {
		raw := mustJSON(t, goodBody(t))
		raw = raw[:len(raw)-1] + "," + extra + "}"
		res := w.Do(t, c, http.MethodPost, "/api/analyses", raw, me.CSRFToken)
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("body with %s = %d, want 400", extra, res.StatusCode)
		}
	}
	if n := w.analysesOf(t, me.User.ID); n != 0 {
		t.Fatalf("%d analyses saved, want 0", n)
	}
	// The same body without the extra field is saved, with the server's score.
	cr := decode[created](t, w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, goodBody(t)), me.CSRFToken))
	got := decode[scored](t, w.Do(t, c, http.MethodGet, "/api/analyses/"+cr.ID, "", ""))
	if got.Score == nil || got.Status != "scored" {
		t.Fatalf("status %q score %v, want scored", got.Status, got.Score)
	}
}

// The shot gate on save (ADR 0010): a shot + view whose gate is off cannot
// be saved or scored, whatever the clip. Pull side-on has no references;
// fast bowling front-on has none (the old CSV bowlers do not count).
func TestAGatedOffShotIsRefusedOnSave(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	steyn := func() pose.Sequence {
		b, err := os.ReadFile(filepath.Join("..", "scoring", "testdata", "view", "dale-steyn-front_on.tbp"))
		if err != nil {
			t.Fatal(err)
		}
		s, err := pose.Decode(b)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}()
	for name, b := range map[string]body{
		"pull, side-on":          {Shot: "pull", Handedness: "right", PoseSequence: refSeq(t, refFiles[1].file)},
		"fast bowling, front-on": {Shot: "fast_bowling", Handedness: "right", PoseSequence: steyn},
	} {
		res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, b), me.CSRFToken)
		e := decode[map[string]string](t, res)
		if res.StatusCode != http.StatusUnprocessableEntity || e["error"] != "shot_not_offered" || e["message"] == "" {
			t.Errorf("%s = %d %v, want 422 shot_not_offered with a message", name, res.StatusCode, e)
		}
	}
	if n := w.analysesOf(t, me.User.ID); n != 0 {
		t.Fatalf("%d analyses saved, want 0", n)
	}
}

type detected struct {
	View  string `json:"view"`
	Guess *struct {
		Code string `json:"code"`
		Name string `json:"name"`
	} `json:"guess"`
	Confidence *float64 `json:"confidence"`
	Candidates []struct {
		Shot     string   `json:"shot"`
		Name     string   `json:"name"`
		Distance *float64 `json:"distance"`
		Reason   string   `json:"reason"`
		Message  string   `json:"message"`
	} `json:"candidates"`
}

// POST /api/analyses/detect guesses the shot among the offered sets of the
// clip's view, and stores nothing.
func TestDetectGuessesAnOfferedShot(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	b := map[string]any{"handedness": "right", "group": "pace", "pose_sequence": refSeq(t, refFiles[0].file)} // Bhuvneshwar Kumar
	res := w.Do(t, c, http.MethodPost, "/api/analyses/detect", mustJSON(t, b), me.CSRFToken)
	if res.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(res.Body)
		t.Fatalf("detect = %d %s", res.StatusCode, raw)
	}
	d := decode[detected](t, res)
	if d.View != "side_on" || d.Guess == nil || d.Guess.Name == "" {
		t.Fatalf("detect = %+v, want a side-on guess with its name", d)
	}
	// The athlete said pace: only fast bowling takes part, even when other
	// test packages (or the e2e tests) open spin or batting sets. One
	// candidate: the guess is it, with no confidence.
	if len(d.Candidates) != 1 || d.Candidates[0].Shot != "fast_bowling" || d.Candidates[0].Distance == nil ||
		d.Guess.Code != "fast_bowling" || d.Confidence != nil {
		t.Errorf("pace clip: guess %q, confidence %v, candidates %+v; want only fast_bowling, no confidence", d.Guess.Code, d.Confidence, d.Candidates)
	}
	if n := w.analysesOf(t, me.User.ID); n != 0 {
		t.Fatalf("detect saved %d analyses, want 0", n)
	}
}

// Detection refuses a clip whose view has no offered shot, and says why a
// clip matches no offered shot.
func TestDetectRefusals(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	steyn, err := os.ReadFile(filepath.Join("..", "scoring", "testdata", "view", "dale-steyn-front_on.tbp"))
	if err != nil {
		t.Fatal(err)
	}
	seq, err := pose.Decode(steyn)
	if err != nil {
		t.Fatal(err)
	}
	res := w.Do(t, c, http.MethodPost, "/api/analyses/detect", mustJSON(t, map[string]any{"handedness": "right", "group": "pace", "pose_sequence": seq}), me.CSRFToken)
	if e := decode[map[string]string](t, res); res.StatusCode != http.StatusUnprocessableEntity || e["error"] != "no_shot_offered" || e["message"] == "" {
		t.Errorf("front-on clip = %d %v, want 422 no_shot_offered", res.StatusCode, e)
	}

	// A person standing still: side-on, but no shot's rules find a shot.
	still := stillBody()
	res = w.Do(t, c, http.MethodPost, "/api/analyses/detect", mustJSON(t, map[string]any{"handedness": "right", "group": "pace", "pose_sequence": still.PoseSequence}), me.CSRFToken)
	d := decode[detected](t, res)
	if res.StatusCode != http.StatusOK || d.Guess != nil || len(d.Candidates) == 0 {
		t.Fatalf("still clip = %d %+v, want 200 with no guess", res.StatusCode, d)
	}
	for _, cand := range d.Candidates {
		if cand.Distance != nil || cand.Reason == "" || cand.Message == "" {
			t.Errorf("candidate %+v: want no distance, a reason and a message", cand)
		}
	}

	// The same checks as a save: shape, handedness, unknown fields.
	for name, raw := range map[string]string{
		"bad handedness": mustJSON(t, map[string]any{"handedness": "both", "group": "pace", "pose_sequence": refSeq(t, refFiles[0].file)}),
		"a shot sent":    `{"handedness":"right","group":"batting","shot":"pull","pose_sequence":{}}`,
		"14 frames":      mustJSON(t, map[string]any{"handedness": "right", "group": "pace", "pose_sequence": map[string]any{"fps": 30, "width": 1280, "height": 720, "frames": frames(14)}}),
	} {
		res := w.Do(t, c, http.MethodPost, "/api/analyses/detect", raw, me.CSRFToken)
		_ = res.Body.Close()
		if res.StatusCode != http.StatusUnprocessableEntity && res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400 or 422", name, res.StatusCode)
		}
	}
	// The athlete must say what they film: batting, pace or spin.
	for _, g := range []string{"", "bowling", "fast"} {
		res := w.Do(t, c, http.MethodPost, "/api/analyses/detect", mustJSON(t, map[string]any{"handedness": "right", "group": g, "pose_sequence": refSeq(t, refFiles[0].file)}), me.CSRFToken)
		if e := decode[map[string]string](t, res); res.StatusCode != http.StatusUnprocessableEntity || e["error"] != "bad_group" || e["message"] == "" {
			t.Errorf("group %q = %d %v, want 422 bad_group", g, res.StatusCode, e)
		}
	}
	// Like every state-changing route, detect needs the CSRF token.
	res = w.Do(t, c, http.MethodPost, "/api/analyses/detect", mustJSON(t, map[string]any{"handedness": "right", "group": "pace", "pose_sequence": seq}), "")
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("detect without CSRF token = %d, want 403", res.StatusCode)
	}
}

// An unclear camera angle is refused before anything is stored, with the
// reason and how to film again.
func TestUnclearViewIsRefused(t *testing.T) {
	w := newWorld(t, false)
	c, me := w.As(t, auth.RoleAthlete)
	b := goodBody(t)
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
		b := goodBody(t)
		edit(&b)
		if res := w.Do(t, c, http.MethodPost, "/api/analyses", mustJSON(t, b), me.CSRFToken); res.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d, want 422", name, res.StatusCode)
		}
	}
}

// The shot list tells the page which shot + views are offered (scored).
func TestShotListMarksScoredViews(t *testing.T) {
	w := newWorld(t, false)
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
		// Fast bowling side-on is open in every test world; pull and front-on
		// fast bowling have no references. Other gates may be open on a
		// shared database (the e2e tests open leg spin side-on).
		switch s.Code {
		case "fast_bowling":
			if !s.Scored["side_on"] || s.Scored["front_on"] {
				t.Errorf("%s scored = %v, want side-on only", s.Code, s.Scored)
			}
		case "pull":
			if s.Scored["side_on"] || s.Scored["front_on"] {
				t.Errorf("%s scored = %v, want neither", s.Code, s.Scored)
			}
		}
	}
}

// Detection runs DTW against every offered reference, so one athlete may
// ask only DetectPerMinute times a minute (reading a clip takes longer).
func TestDetectIsRateLimitedPerAthlete(t *testing.T) {
	w := newWorld(t, false)
	w.svc.DetectPerMinute = 2
	c, me := w.As(t, auth.RoleAthlete)
	other, otherMe := w.As(t, auth.RoleAthlete)
	b := mustJSON(t, map[string]any{"handedness": "right", "group": "pace", "pose_sequence": refSeq(t, refFiles[0].file)})
	for i, want := range []int{200, 200, 429} {
		res := w.Do(t, c, http.MethodPost, "/api/analyses/detect", b, me.CSRFToken)
		_ = res.Body.Close()
		if res.StatusCode != want {
			t.Errorf("detect %d = %d, want %d", i+1, res.StatusCode, want)
		}
	}
	// Another athlete has a limit of their own.
	res := w.Do(t, other, http.MethodPost, "/api/analyses/detect", b, otherMe.CSRFToken)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Errorf("another athlete's detect = %d, want 200", res.StatusCode)
	}
}
