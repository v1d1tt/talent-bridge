package coach

import (
	"slices"
	"strings"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

func TestCatalogueRules(t *testing.T) {
	general := Drill{Code: GeneralDrill, Name: "Target bowling"}
	cases := []struct {
		name   string
		drills []Drill
		want   string
	}{
		{"twice", []Drill{general, general}, "twice"},
		{"unknown fault type", []Drill{general, {Code: "x", Name: "X", Fixes: []string{"elbow.bent"}}}, "unknown fault type"},
		{"no general drill", []Drill{{Code: "x", Name: "X"}}, GeneralDrill},
		{"no name", []Drill{general, {Code: "x"}}, "no code or name"},
	}
	for _, c := range cases {
		if _, err := NewCatalogue(c.drills); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

// Every fault type of the coached sheet (fast bowling, side-on) has a
// drill, except a bowling arm straighter than the pros' (not a fault worth
// a drill; owner-approved catalogue, 2026-11-30). Other shots and views are
// not coached yet (CoachedShots).
func TestEveryFaultTypeHasADrill(t *testing.T) {
	cat := testCatalogue(t)
	fast, _ := scoring.ShotByCode("fast_bowling")
	seen := map[string]bool{}
	for _, cell := range fast.Cells(scoring.SideOn) {
		for _, d := range []string{Low, High} {
			ft := cell.Metric + "." + d
			if seen[ft] {
				continue
			}
			seen[ft] = true
			if got := len(cat.For(ft)); (got == 0) != (ft == "bowling_elbow.high") {
				t.Errorf("%s: %d drills", ft, got)
			}
		}
	}
}

func fault(phase, metric string, value, lo, hi float64) scoring.Fault {
	return scoring.Fault{Phase: phase, Metric: metric, Value: value, Lo: lo, Hi: hi, Size: 1, Weight: 1}
}

func codes(w Week) []string {
	var out []string
	for _, d := range w.Drills {
		out = append(out, d.Code)
	}
	return out
}

func TestPlanSchedule(t *testing.T) {
	cat := testCatalogue(t)
	knee := fault(scoring.ReleasePhase, scoring.FrontKnee, 140, 158, 170)          // front_knee.low: 3 drills
	elbow := fault(scoring.ReleasePhase, scoring.BowlingElbow, 150, 165, 178)      // bowling_elbow.low: 3 drills
	stride := fault(scoring.FrontFootContact, scoring.StrideLength, 2.6, 1.8, 2.1) // stride_length.high: 1 drill
	p, err := BuildPlan(cat, []scoring.Fault{knee, elbow, stride})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"brace_walkthrough", "step_and_bowl", GeneralDrill},                              // fault 1 twice
		{"single_leg_landing", "towel_drill", GeneralDrill},                               // fault 1 + fault 2
		{"wall_arm_circles", "stride_markers_shorter", GeneralDrill},                      // fault 2 + fault 3
		{"brace_walkthrough", "kneeling_bowling", "stride_markers_shorter", GeneralDrill}, // one each
	}
	if len(p.Weeks) != Weeks {
		t.Fatalf("%d weeks", len(p.Weeks))
	}
	for i, w := range p.Weeks {
		if w.Week != i+1 || !slices.Equal(codes(w), want[i]) {
			t.Errorf("week %d: %v, want %v", w.Week, codes(w), want[i])
		}
		for _, d := range w.Drills {
			if _, ok := cat.Get(d.Code); !ok {
				t.Errorf("week %d: %q is not in the catalogue", w.Week, d.Code)
			}
		}
	}
	if !slices.Equal(p.Focus, []string{"release.front_knee", "release.bowling_elbow", "front_foot_contact.stride_length"}) {
		t.Errorf("focus %v", p.Focus)
	}
	if !slices.Equal(p.Weeks[2].Focus, []string{"release.bowling_elbow", "front_foot_contact.stride_length"}) {
		t.Errorf("week 3 focus %v", p.Weeks[2].Focus)
	}
}

func TestPlanEdges(t *testing.T) {
	cat := testCatalogue(t)
	none, err := BuildPlan(cat, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range none.Weeks {
		if !slices.Equal(codes(w), []string{GeneralDrill}) {
			t.Errorf("no fault, week %d: %v", w.Week, codes(w))
		}
	}
	// A fault type with no drill adds only the general drill.
	straight := fault(scoring.ReleasePhase, scoring.BowlingElbow, 180, 160, 175)
	p, err := BuildPlan(cat, []scoring.Fault{straight})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(codes(p.Weeks[0]), []string{GeneralDrill}) {
		t.Errorf("straight arm, week 1: %v", codes(p.Weeks[0]))
	}
	four := []scoring.Fault{straight, straight, straight, straight}
	if _, err := BuildPlan(cat, four); err == nil {
		t.Error("4 faults: no error")
	}
}
