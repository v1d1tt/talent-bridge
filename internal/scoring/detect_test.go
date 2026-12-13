package scoring_test

import (
	"fmt"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// shot returns a shot of the list by code.
func shot(t testing.TB, code string) scoring.Shot {
	t.Helper()
	s, ok := scoring.ShotByCode(code)
	if !ok {
		t.Fatalf("no shot %q", code)
	}
	return s
}

// drives is a synthetic cover drive set: drive() with the hands' swing
// stretched by a different amount per player, so the players differ by a
// few degrees, as pros do.
func drives(t testing.TB, stretch ...float64) scoring.Set {
	set := scoring.Set{Shot: shot(t, "cover_drive"), View: scoring.SideOn}
	for i, k := range stretch {
		m := drive()
		for f := range m {
			m[f].handX *= k
			m[f].handY *= k
		}
		set.Refs = append(set.Refs, scoring.Reference{ID: fmt.Sprintf("drive-%d", i), Player: fmt.Sprintf("Synthetic %c", 'A'+i),
			Handedness: scoring.Right, Seq: drawAction(scoring.SideOn, m)})
	}
	return set
}

func TestDetectFindsTheNearestSet(t *testing.T) {
	bowlers := refSet(t)
	sets := []scoring.Set{fbSet(bowlers[1:]), drives(t, 0.8, 1.0, 1.25)}

	// A held-out bowler is fast bowling; a new drive is a cover drive.
	for _, tt := range []struct {
		name string
		ref  scoring.Reference
		want string
	}{
		{"a pro bowler", bowlers[0], "fast_bowling"},
		{"a new drive", drives(t, 1.1).Refs[0], "cover_drive"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, err := scoring.Detect(sets, tt.ref.Seq, tt.ref.Handedness)
			if err != nil {
				t.Fatal(err)
			}
			if d.Guess != tt.want || d.View != scoring.SideOn {
				t.Fatalf("guess %q (%s), want %q: %+v", d.Guess, d.View, tt.want, d.Candidates)
			}
			// The confidence is the gap to the second set. A second set whose
			// rules refuse the clip (a drive has no delivery stride) is
			// infinitely far: confidence 1.
			if d.Confidence == nil {
				t.Fatalf("no confidence: %+v", d.Candidates)
			}
			want := 1.0
			if d2 := d.Candidates[1].Distance; d2 != nil {
				want = (*d2 - *d.Candidates[0].Distance) / *d2
			}
			if *d.Confidence < want-0.01 || *d.Confidence > want+0.01 || *d.Confidence <= 0 {
				t.Fatalf("confidence %.2f, want %.2f: %+v", *d.Confidence, want, d.Candidates)
			}
		})
	}
}

// With only one set of the clip's view there is nothing to compare: the
// guess stands, with no confidence.
func TestDetectWithOneSetHasNoConfidence(t *testing.T) {
	bowlers := refSet(t)
	d, err := scoring.Detect([]scoring.Set{fbSet(bowlers[1:])}, bowlers[0].Seq, bowlers[0].Handedness)
	if err != nil {
		t.Fatal(err)
	}
	if d.Guess != "fast_bowling" || d.Confidence != nil {
		t.Fatalf("guess %q, confidence %v; want fast_bowling and none", d.Guess, d.Confidence)
	}
}

// A set whose rules refuse the clip is listed, last, with the reason; a
// view with no set at all is refused.
func TestDetectRefusals(t *testing.T) {
	bowlers := refSet(t)
	still := make([]move, 40)
	for f := range still {
		still[f] = move{gap: 0.5, handY: 0.5}
	}
	d, err := scoring.Detect([]scoring.Set{fbSet(bowlers), drives(t, 0.8, 1.0, 1.25)}, drawAction(scoring.SideOn, still), scoring.Right)
	if err != nil {
		t.Fatal(err)
	}
	if d.Guess != "" || len(d.Candidates) != 2 {
		t.Fatalf("guess %q, candidates %+v; want no guess and 2 refused", d.Guess, d.Candidates)
	}
	for _, c := range d.Candidates {
		if c.Distance != nil || c.Reason == "" || c.Message == "" {
			t.Errorf("candidate %+v: want no distance, a reason and a message", c)
		}
	}

	_, err = scoring.Detect([]scoring.Set{fbSet(bowlers)}, load(t, "view/dale-steyn-front_on.tbp"), scoring.Right)
	if r := rejection(t, err); r.Reason != "no_shot_offered" {
		t.Fatalf("reason %q, want no_shot_offered", r.Reason)
	}
}

// A clip that is one of the references does not pull its set's distance
// to 0: that reference is left out of the mean (ADR 0010).
func TestDetectLeavesOutANearDuplicate(t *testing.T) {
	bowlers := refSet(t)
	d, err := scoring.Detect([]scoring.Set{fbSet(bowlers)}, bowlers[0].Seq, bowlers[0].Handedness)
	if err != nil {
		t.Fatal(err)
	}
	withSelf := *d.Candidates[0].Distance
	d, err = scoring.Detect([]scoring.Set{fbSet(bowlers[1:])}, bowlers[0].Seq, bowlers[0].Handedness)
	if err != nil {
		t.Fatal(err)
	}
	if withSelf == 0 || withSelf != *d.Candidates[0].Distance {
		t.Fatalf("distance with itself in the set %.1f, without %.1f; want equal and not 0", withSelf, *d.Candidates[0].Distance)
	}
}

// The detection accuracy test on synthetic sets: every held-out reference
// of the two sets is found as its own shot.
func TestDetectionLeaveOneOutOnSyntheticSets(t *testing.T) {
	results, acc := scoring.DetectionLeaveOneOut([]scoring.Set{fbSet(refSet(t)), drives(t, 0.8, 1.0, 1.25)})
	if len(results) != 6 {
		t.Fatalf("%d results, want 6", len(results))
	}
	for _, r := range results {
		t.Logf("%-20s %-12s detected %-12s at %5.1f among %d sets", r.Player, r.Shot, r.Detected, r.Distance, r.Sets)
	}
	if acc != 1 {
		t.Fatalf("accuracy %.2f, want 1", acc)
	}
}

// MinDetectionAccuracy: the share of held-out references the detection
// test must find as their own shot. With one open set today every held-out
// reference has one candidate and the test is easy; it bites as soon as a
// second set of the same view is exported (docs/learning/06.md).
const MinDetectionAccuracy = 0.8

// The detection accuracy test (CI): every exported reference is taken out
// of its set and detected among all exported sets of its view.
func TestDetectionAccuracy(t *testing.T) {
	results, acc := scoring.DetectionLeaveOneOut(refSets(t))
	for _, r := range results {
		mark := "ok"
		if !r.Correct {
			mark = "WRONG"
		}
		t.Logf("%-5s %-20s %-16s %-8s detected %-16s at %5.1f among %d sets", mark, r.Player, r.Shot, r.View, r.Detected, r.Distance, r.Sets)
	}
	t.Logf("accuracy %.2f over %d references", acc, len(results))
	if len(results) == 0 || acc < MinDetectionAccuracy {
		t.Fatalf("detection accuracy %.2f over %d references, want at least %.2f", acc, len(results), MinDetectionAccuracy)
	}
}

// The owner's own batting clips (filmed indoors on a phone, labelled by
// him) against the exported batting sets. Before the stride rule ignored
// one-frame jumps of the feet gap and detection looked past contact, the
// cover drive cover-drive-2 and the forward defence were swapped
// (docs/learning/detection-mixup.md). cover-drive-2 holds the bat low for
// about a second after contact, like a defence: it is still a close call,
// so the page must call it unsure and let the athlete pick.
func TestDetectOwnBattingClips(t *testing.T) {
	var batting []scoring.Set
	for _, s := range refSets(t) {
		if s.Shot.Group() == "batting" {
			batting = append(batting, s)
		}
	}
	for _, tc := range []struct {
		file, want string
		unsure     bool
	}{
		{"athletes/cover-drive-1.tbp", "cover_drive", false},
		{"athletes/forward-defence-1.tbp", "forward_defence", false},
		{"athletes/cover-drive-2.tbp", "", true},
	} {
		d, err := scoring.Detect(batting, load(t, tc.file), scoring.Right)
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		t.Logf("%s: guess %s, confidence %.2f", tc.file, d.Guess, *d.Confidence)
		if tc.want != "" && d.Guess != tc.want {
			t.Errorf("%s: guessed %s, want %s", tc.file, d.Guess, tc.want)
		}
		if tc.unsure && *d.Confidence >= 0.1 {
			t.Errorf("%s: confidence %.2f, want under 0.1 (Unsure) for a wrong close call", tc.file, *d.Confidence)
		}
	}
}
