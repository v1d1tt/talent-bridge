package coach

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// pickedModel is the model the eval pins (testdata/eval/picked.txt, written
// by cmd/coach-eval after a recording). The live app reads its model ID from
// the COACH_MODEL setting; this file says which recording CI checks.
func pickedModel(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(EvalDir, "picked.txt"))
	if os.IsNotExist(err) {
		t.Skip("no recorded model yet: run cmd/coach-eval with GEMINI_API_KEY")
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func sortedNames(m map[string]Session) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestEval replays every recorded model on every session and prints the
// table. The picked model must be grounded on every session.
func TestEval(t *testing.T) {
	picked := pickedModel(t)
	cat := testCatalogue(t)
	sessions := evalSessions(t)
	dirs, _ := filepath.Glob(filepath.Join(EvalDir, "cassettes", "*"))
	var runs []EvalRun
	for _, dir := range dirs {
		modelID := filepath.Base(dir)
		for _, name := range sortedNames(sessions) {
			c, err := LoadCassette(CassettePath(EvalDir, modelID, name))
			if err != nil {
				if modelID == picked {
					t.Errorf("%s: no recording of %s: %v", modelID, name, err)
				}
				continue
			}
			rp := NewReplay(c)
			r, _, err := EvalOne(context.Background(), name, sessions[name], rp, cat, time.Minute, rp.RecordedMS)
			if err != nil {
				t.Fatal(err)
			}
			if r.Reason == ReasonModelError {
				t.Errorf("%s / %s: the replay failed (a stale cassette? record again)", modelID, name)
			}
			if modelID == picked && !r.Grounded {
				t.Errorf("%s / %s: not grounded (%s): %v", modelID, name, r.Reason, r.Problems)
			}
			runs = append(runs, r)
		}
	}
	t.Logf("picked: %s\n%s", picked, Table(Summarize(runs, nil)))
}

// plantNumber changes the last submitted reply of a recording: it adds a
// wrong number of degrees to the fix-first note. The number is near the
// athlete's own value but equal to no tool value of the session.
func plantNumber(t *testing.T, c Cassette, s Session, cat *Catalogue) (Cassette, int) {
	t.Helper()
	var planted Cassette
	b, _ := json.Marshal(c)
	_ = json.Unmarshal(b, &planted) // a deep copy
	calls := toolCalls(t, s, cat, topCodes(s, MaxFocus))
	for _, p := range scoring.PhaseNames {
		for _, m := range scoring.MetricNames {
			r, _ := Compare(s, CompareArgs{Phase: p, Metric: m})
			calls = append(calls, call{ToolCompareToPro, r})
		}
	}
	wrong := unusedDegrees(calls, int(Faults(s).Faults[0].You)+3)
	for _, rc := range slices.Backward(planted.Calls) {
		for _, p := range rc.Response.Content.Parts {
			if fc := p.FunctionCall; fc != nil && fc.Name == ToolSubmit {
				ff, _ := fc.Args["fix_first"].(map[string]any)
				ff["note"] = fmt.Sprint(ff["note"]) + fmt.Sprintf(" At release you were %d°.", wrong)
				return planted, wrong
			}
		}
	}
	t.Fatal("the recording has no submit_coaching call")
	return planted, 0
}

// The acceptance check of issue #7, on the recorded model: plant a wrong
// number in each recorded reply, replay, and the harness must refuse it.
func TestEvalCatchesPlantedNumber(t *testing.T) {
	picked := pickedModel(t)
	cat := testCatalogue(t)
	for _, name := range sortedNames(evalSessions(t)) {
		s := evalSession(t, name)
		if len(s.Faults) == 0 {
			continue
		}
		c, err := LoadCassette(CassettePath(EvalDir, picked, name))
		if err != nil {
			t.Fatal(err)
		}
		planted, wrong := plantNumber(t, c, s, cat)
		rp := NewReplay(planted)
		rp.SkipHash, rp.EndWhenEmpty = true, true
		r, _, err := EvalOne(context.Background(), name, s, rp, cat, time.Minute, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.Grounded || r.Reason != ReasonNotGrounded || !slices.Contains(rules(r.Problems), RuleNumber) {
			t.Errorf("%s: planted %d° was not caught: %+v", name, wrong, r)
		}
	}
}

// The harness itself, with no API key: record the scripted model on every
// session, replay the recordings, and get the same coaching. A changed
// session makes the replay stale; a planted number is caught.
func TestRecordReplayRoundTrip(t *testing.T) {
	cat := testCatalogue(t)
	dir := t.TempDir()
	for _, name := range sortedNames(evalSessions(t)) {
		s := evalSession(t, name)
		rec := &Recorder{LLM: &scripted{replies: []Reply{templateReply(t, s, cat)}}}
		want, err := (&Coach{Model: rec, Catalogue: cat}).Run(context.Background(), s)
		if err != nil || want.Source != SourceAgent {
			t.Fatalf("%s: record: %v %+v", name, err, want.Problems)
		}
		path := CassettePath(dir, "scripted", name)
		if err := SaveCassette(path, rec.Cassette()); err != nil {
			t.Fatal(err)
		}
		c, err := LoadCassette(path)
		if err != nil {
			t.Fatal(err)
		}

		r, got, err := EvalOne(context.Background(), name, s, NewReplay(c), cat, time.Minute, nil)
		if err != nil || !r.Grounded || !r.FirstTry {
			t.Fatalf("%s: replay: %v %+v", name, err, r)
		}
		if stringify(got.Reply) != stringify(want.Reply) || stringify(got.Plan) != stringify(want.Plan) {
			t.Errorf("%s: the replay differs from the recording", name)
		}

		changed := s
		changed.Score++
		if r, _, _ := EvalOne(context.Background(), name, changed, NewReplay(c), cat, time.Minute, nil); r.Reason != ReasonModelError {
			t.Errorf("%s: a changed session replayed as %q, want a stale-cassette error", name, r.Reason)
		}

		if len(s.Faults) > 0 {
			planted, wrong := plantNumber(t, c, s, cat)
			rp := NewReplay(planted)
			rp.SkipHash, rp.EndWhenEmpty = true, true
			if r, _, _ := EvalOne(context.Background(), name, s, rp, cat, time.Minute, nil); r.Grounded || !slices.Contains(rules(r.Problems), RuleNumber) {
				t.Errorf("%s: planted %d° was not caught: %+v", name, wrong, r)
			}
		}
	}
}
