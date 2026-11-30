package scoring_test

import (
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// The expected frames were read by eye from the source videos, frame by
// frame (docs/learning/05.md shows how). Back-foot contact is the gather:
// the last frame with the back foot down and the front knee tucked, before
// the front leg reaches out. The clips are slow-motion replays
// with repeated frames, so a rule may be a few frames off; 5 frames is
// about 1/6 s of replay and well under 1/10 s of real time.
const phaseSlack = 5

var fastBowling, _ = scoring.ShotByCode("fast_bowling")

func TestPhasesOfTheReferences(t *testing.T) {
	tests := []struct {
		file          string
		bfc, ffc, rel int
		name          string
	}{
		// Bowling arm seen in every frame.
		{"refs/fast_bowling-side_on/e204d325-98ee-436c-83c5-f0e72c6ad9cc.tbp", 100, 116, 139, "Bhuvneshwar Kumar"},
		{"refs/fast_bowling-side_on/e55e2255-aed1-4929-8eb6-32a0cf1ffccc.tbp", 56, 80, 97, "Hardik Pandya"},
		// Filmed from the non-bowling side, with a panning camera: the
		// bowling arm is hidden (visibility under 0.5) for most of the stride.
		{"refs/fast_bowling-side_on/c33e4c60-1a43-4818-a254-418168be79e9.tbp", 157, 188, 197, "Andrew Tye"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := scoring.Prepare(load(t, tt.file), scoring.Right)
			if err != nil {
				t.Fatal(err)
			}
			p, err := fastBowling.FindPhases(c)
			if err != nil {
				t.Fatal(err)
			}
			check := func(what string, got, want int) {
				if got < want-phaseSlack || got > want+phaseSlack {
					t.Errorf("%s at frame %d, want %d ± %d", what, got, want, phaseSlack)
				}
			}
			bfc, ffc, rel := p[scoring.BackFootContact], p[scoring.FrontFootContact], p[scoring.ReleasePhase]
			check("back-foot contact", bfc, tt.bfc)
			check("front-foot contact", ffc, tt.ffc)
			check("release", rel, tt.rel)
			if bfc >= ffc || ffc >= rel {
				t.Errorf("phases out of order: %+v", p)
			}
		})
	}
}

// A clip with no delivery stride (here: someone standing still) has no
// phases. It is refused with a reason and how to film again.
func TestNoDeliveryIsRejected(t *testing.T) {
	c, err := scoring.Prepare(still(body(20, 10)), scoring.Right)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fastBowling.FindPhases(c)
	if r := rejection(t, err); r.Reason != "no_delivery" {
		t.Fatalf("reason = %q, want no_delivery", r.Reason)
	}
}
