package scoring_test

import (
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// The score formula (score.go). Expected values are worked by hand:
// closeness = 100 * e^(-cost/25); each fault takes 5 * weight * size
// points, with size capped at 3; the result is rounded and kept in 0..100.
func TestTotal(t *testing.T) {
	f := func(size, weight float64) scoring.Fault { return scoring.Fault{Size: size, Weight: weight} }
	tests := []struct {
		name   string
		cost   float64
		faults []scoring.Fault
		want   int
	}{
		{"same as the pro", 0, nil, 100},
		{"10 degrees off on average", 10, nil, 67},            // 100 * e^-0.4 = 67.03
		{"25 degrees off on average", 25, nil, 37},            // 100 * e^-1 = 36.79
		{"one small fault", 10, []scoring.Fault{f(1, 1)}, 62}, // 67.03 - 5
		{"a heavy fault", 10, []scoring.Fault{f(2, 1.5)}, 52}, // 67.03 - 15
		{"a huge fault is capped", 10, []scoring.Fault{f(9, 1)}, 52},
		{"two faults add up", 0, []scoring.Fault{f(1, 1), f(1.5, 0.5)}, 91}, // 100 - 5 - 3.75 = 91.25
		{"never below 0", 60, []scoring.Fault{f(3, 1.5), f(3, 1.5), f(3, 1)}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := scoring.Total(tt.cost, tt.faults); got != tt.want {
				t.Fatalf("Total = %d, want %d", got, tt.want)
			}
		})
	}
}

// A reference scored against a set that holds itself is its own closest
// pro, at distance 0, inside every range: no faults and a full score.
func TestAReferenceMatchesItself(t *testing.T) {
	refs := refSet(t)
	r, err := scoring.FastBowling(refs[0].Seq, refs[0].Handedness, refs)
	if err != nil {
		t.Fatal(err)
	}
	if r.Closest.ID != refs[0].ID || r.Closest.Cost != 0 {
		t.Fatalf("closest = %+v, want %s at cost 0", r.Closest, refs[0].ID)
	}
	if len(r.Faults) != 0 || r.Score != 100 {
		t.Fatalf("score %d with faults %+v, want 100 and none", r.Score, r.Faults)
	}
	// The skeleton plate: one drawing per phase, athlete over the closest
	// pro at the same phase. Here both are the same clip.
	if len(r.Plate) != len(scoring.PhaseNames) {
		t.Fatalf("plate has %d phases, want %d", len(r.Plate), len(scoring.PhaseNames))
	}
	for i, pl := range r.Plate {
		if pl.Phase != scoring.PhaseNames[i] || pl.Athlete != pl.Pro {
			t.Errorf("plate %d: phase %q, athlete and pro differ: %v", i, pl.Phase, pl.Athlete != pl.Pro)
		}
		if hip := pl.Athlete[scoring.LHip][0] + pl.Athlete[scoring.RHip][0]; hip > 0.002 || hip < -0.002 {
			t.Errorf("plate %d: hips not centred (%.3f)", i, hip)
		}
	}
}

// Faults are ranked by size x weight, and the sheet marks the same cells.
func TestFaultsAreRankedAndMarked(t *testing.T) {
	refs := refSet(t)
	r, err := scoring.FastBowling(refs[0].Seq, refs[0].Handedness, refs[1:])
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(r.Faults); i++ {
		if r.Faults[i-1].Size*r.Faults[i-1].Weight < r.Faults[i].Size*r.Faults[i].Weight {
			t.Fatalf("faults out of order: %+v", r.Faults)
		}
	}
	marked := 0
	for _, m := range r.Sheet {
		if m.Fault {
			marked++
		}
	}
	if marked != len(r.Faults) {
		t.Fatalf("%d fault marks on the sheet, %d faults", marked, len(r.Faults))
	}
	if len(r.Sheet) != len(scoring.Cells) {
		t.Fatalf("sheet has %d cells, want %d", len(r.Sheet), len(scoring.Cells))
	}
}

// The leave-one-pro-out test (GLOSSARY, ADR 0002): each reference, scored
// against the others of its set, must reach the gate threshold. This is
// the CI check of the fast bowling side-on gate. It shows only that pros
// score high; it does not prove that amateur scores are well ordered.
func TestLeaveOneProOut(t *testing.T) {
	results, err := scoring.LeaveOneOut(refSet(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		t.Logf("%-20s score %3d  closest %-20s cost %5.1f  faults %d", r.Player, r.Score, r.ClosestPlayer, r.Cost, r.Faults)
		if r.Score < scoring.GateThreshold {
			t.Errorf("%s scored %d against the other pros, under the gate threshold %d", r.Player, r.Score, scoring.GateThreshold)
		}
	}
	if !scoring.GatePasses(results) {
		t.Error("GatePasses is false")
	}
}

// A clip in another view than the reference set is not compared with it.
func TestViewMustMatchTheReferenceSet(t *testing.T) {
	_, err := scoring.FastBowling(load(t, "view/dale-steyn-front_on.tbp"), scoring.Right, refSet(t))
	if r := rejection(t, err); r.Reason != "view_not_scored" {
		t.Fatalf("reason = %q, want view_not_scored", r.Reason)
	}
}
