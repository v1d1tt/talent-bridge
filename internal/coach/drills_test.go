package coach

import (
	"strings"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

func TestCatalogueRules(t *testing.T) {
	ok := Drill{Code: "a", Name: "A", Group: GroupFast}
	cases := []struct {
		name   string
		drills []Drill
		want   string
	}{
		{"twice", []Drill{ok, ok}, "twice"},
		{"unknown fault type", []Drill{{Code: "x", Name: "X", Group: GroupFast, Fixes: []string{"elbow.bent"}}}, "unknown fault type"},
		{"unknown group", []Drill{{Code: "x", Name: "X", Group: "keeping"}}, "unknown group"},
		{"no name", []Drill{{Code: "x", Group: GroupFast}}, "no code or name"},
	}
	for _, c := range cases {
		if _, err := NewCatalogue(c.drills); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestGroupOf(t *testing.T) {
	cases := map[string]string{
		"fast_bowling": GroupFast, "off_spin": GroupSpin, "leg_spin": GroupSpin,
		"cover_drive": GroupBatting, "pull": GroupBatting, "reverse_sweep": GroupBatting,
	}
	for shot, want := range cases {
		if got := GroupOf(shot); got != want {
			t.Errorf("GroupOf(%s) = %s, want %s", shot, got, want)
		}
	}
}

// groupShots are one shot of each drill group.
var groupShots = map[string]string{GroupFast: "fast_bowling", GroupSpin: "off_spin", GroupBatting: "cover_drive"}

// Every fault type the scoring can produce for a group, in either view,
// has a drill and the server's advice. The one gap on purpose: a bowling
// arm straighter than the pros' gets advice but no drill (not a fault worth
// a drill; owner-approved catalogue, 2026-11-30).
func TestEveryFaultTypeHasADrillAndAdvice(t *testing.T) {
	cat := testCatalogue(t)
	for group, code := range groupShots {
		shot, _ := scoring.ShotByCode(code)
		seen := map[string]bool{}
		for _, v := range scoring.Views {
			for _, cell := range shot.Cells(v) {
				for _, d := range []string{Low, High} {
					ft := cell.Metric + "." + d
					if seen[ft] {
						continue
					}
					seen[ft] = true
					if adviceFor(group, ft) == "" {
						t.Errorf("%s %s: no advice", group, ft)
					}
					noDrill := len(cat.For(group, ft)) == 0
					if noDrill != (ft == "bowling_elbow.high") {
						t.Errorf("%s %s: %d drills", group, ft, len(cat.For(group, ft)))
					}
				}
			}
		}
	}
}

// The same fault type gets different drills for a batter and a bowler: a
// bent front knee means different things at the crease.
func TestDrillsDependOnTheGroup(t *testing.T) {
	cat := testCatalogue(t)
	knee := []scoring.Fault{{Phase: "contact", Metric: scoring.FrontKnee, Value: 120, Lo: 140, Hi: 160, Size: 1, Weight: 1}}
	bat := DrillsFor(cat, GroupBatting, knee)
	fast := DrillsFor(cat, GroupFast, knee)
	if len(bat) != 1 || len(fast) != 1 || len(bat[0].Drills) == 0 || len(fast[0].Drills) == 0 {
		t.Fatalf("batting %+v, fast %+v", bat, fast)
	}
	if bat[0].Drills[0].Code == fast[0].Drills[0].Code {
		t.Errorf("same drill %q for a batter and a bowler", bat[0].Drills[0].Code)
	}
	for _, d := range fast[0].Drills {
		if cd, _ := cat.Get(d.Code); cd.Group != GroupFast {
			t.Errorf("%s is not a fast bowling drill", d.Code)
		}
	}
	if len(fast[0].Drills) > MaxDrills {
		t.Errorf("%d drills, max %d", len(fast[0].Drills), MaxDrills)
	}
}
