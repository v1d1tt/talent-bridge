package scoring_test

import (
	"fmt"
	"slices"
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

// The near-duplicate rule (ADR 0010): a clip that is one of the references
// is not compared with itself. In slice 5 it scored 100 with itself as the
// closest pro; now that reference is left out and listed, and the clip
// scores against the other pros: the same as its leave-one-pro-out score.
func TestAReferenceIsNotItsOwnPro(t *testing.T) {
	refs := refSet(t)
	r, err := scoring.Score(fbSet(refs), refs[0].Seq, refs[0].Handedness)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Excluded) != 1 || r.Excluded[0].ID != refs[0].ID || r.Excluded[0].Cost != 0 {
		t.Fatalf("excluded = %+v, want only %s at cost 0", r.Excluded, refs[0].ID)
	}
	if len(r.Matches) != 2 || r.Closest.ID == refs[0].ID {
		t.Fatalf("matches = %+v, want the 2 other pros", r.Matches)
	}
	others, err := scoring.Score(fbSet(refs[1:]), refs[0].Seq, refs[0].Handedness)
	if err != nil {
		t.Fatal(err)
	}
	if r.Score != others.Score || r.Score == 100 {
		t.Fatalf("score %d, want %d (against the others), not 100", r.Score, others.Score)
	}
	// The skeleton plate: one drawing per phase, athlete over the closest
	// pro at the same phase, hips centred.
	if len(r.Plate) != len(scoring.BowlingPhases) {
		t.Fatalf("plate has %d phases, want %d", len(r.Plate), len(scoring.BowlingPhases))
	}
	for i, pl := range r.Plate {
		if pl.Phase != scoring.BowlingPhases[i] || pl.Athlete == pl.Pro {
			t.Errorf("plate %d: phase %q, athlete drawn as the pro: %v", i, pl.Phase, pl.Athlete == pl.Pro)
		}
		if hip := pl.Athlete[scoring.LHip][0] + pl.Athlete[scoring.RHip][0]; hip > 0.002 || hip < -0.002 {
			t.Errorf("plate %d: hips not centred (%.3f)", i, hip)
		}
	}
}

// A set made only of copies of one clip has no other pro: scoring refuses,
// and its leave-one-pro-out test cannot pass, so three copies of one video
// never open a gate.
func TestCopiesOfOneClipAreNotASet(t *testing.T) {
	ref := refSet(t)[0]
	copies := []scoring.Reference{ref, ref, ref}
	for i := range copies {
		copies[i].ID = fmt.Sprintf("copy-%d", i)
	}
	_, err := scoring.Score(fbSet(copies), ref.Seq, ref.Handedness)
	if r := rejection(t, err); r.Reason != "matches_reference" {
		t.Fatalf("reason = %q, want matches_reference", r.Reason)
	}
	results, err := scoring.LeaveOneOut(fbSet(copies))
	if err == nil || scoring.GatePasses(results) {
		t.Fatalf("leave-one-pro-out of copies: err %v, results %+v; want an error and a closed gate", err, results)
	}
	// Two different pros and a copy of one: 3 references, 2 clips. Each
	// reference needs 2 other different clips, so this fails too.
	refs := refSet(t)
	twoAndACopy := []scoring.Reference{refs[0], refs[1], refs[1]}
	twoAndACopy[2].ID = "copy"
	if results, err := scoring.LeaveOneOut(fbSet(twoAndACopy)); err == nil || scoring.GatePasses(results) {
		t.Fatalf("two clips and a copy: err %v, results %+v; want an error", err, results)
	}
	// Copies next to 3 different clips are harmless (the shared test
	// database holds the fixtures many times).
	doubled := slices.Concat(refs, refs)
	if results, err := scoring.LeaveOneOut(fbSet(doubled)); err != nil || !scoring.GatePasses(results) {
		t.Fatalf("each clip twice: err %v; want a pass", err)
	}
}

// Faults are ranked by size x weight, and the sheet marks the same cells.
func TestFaultsAreRankedAndMarked(t *testing.T) {
	refs := refSet(t)
	r, err := scoring.Score(fbSet(refs[1:]), refs[0].Seq, refs[0].Handedness)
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
	if len(r.Sheet) != len(scoring.BowlingSideOn) {
		t.Fatalf("sheet has %d cells, want %d", len(r.Sheet), len(scoring.BowlingSideOn))
	}
}

// The leave-one-pro-out test (GLOSSARY, ADR 0002): each reference, scored
// against the others of its set, must reach the gate threshold. This is
// the CI check of every exported set (each is a set whose gate is open on
// the live server). It shows only that pros score high; it does not prove
// that amateur scores are well ordered.
func TestLeaveOneProOut(t *testing.T) {
	for _, set := range refSets(t) {
		t.Run(set.Shot.Code+"-"+string(set.View), func(t *testing.T) {
			results, err := scoring.LeaveOneOut(set)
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
		})
	}
}

// A clip in another view than the reference set is not compared with it.
func TestViewMustMatchTheReferenceSet(t *testing.T) {
	_, err := scoring.Score(fbSet(refSet(t)), load(t, "view/dale-steyn-front_on.tbp"), scoring.Right)
	if r := rejection(t, err); r.Reason != "view_not_scored" {
		t.Fatalf("reason = %q, want view_not_scored", r.Reason)
	}
}
