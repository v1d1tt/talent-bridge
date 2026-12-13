package scoring

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/v1d1tt/talent-bridge/internal/dtw"
	"github.com/v1d1tt/talent-bridge/internal/pose"
)

// Shot detection (ADR 0002 point 7, ADR 0010): the shot of a clip is the
// reference set nearest to it, among the sets of the clip's view (and of
// the group the athlete chose, see InGroup). A set's distance is the mean
// DTW distance to its DetectNearest nearest references, not to all of
// them: with the mean over all, a set of a few clips of the same bowlers
// was nearer to every bowling clip than a large set of many bowlers. For each set, the clip is read with that shot's
// phase rules (a bowling action has no batting stance, and the other way
// round); a set whose rules refuse the clip does not match. All sets are
// compared on the same joint angles (detectFeatures), so their distances
// are in the same unit, degrees per aligned frame.

// Candidate is one shot's line in a detection.
type Candidate struct {
	Shot string `json:"shot"`
	// Distance is the mean DTW distance to the set's DetectNearest nearest
	// references. Nil when
	// the shot's rules refuse the clip; Reason and Message say why.
	Distance *float64 `json:"distance"`
	Reason   string   `json:"reason,omitempty"`
	Message  string   `json:"message,omitempty"`
}

// Detection is the server's guess of a clip's shot.
type Detection struct {
	View View `json:"view"`
	// Guess is the nearest shot; empty when no shot matches.
	Guess string `json:"guess"`
	// Confidence is the gap to the second-nearest shot, as a share of the
	// second's distance: (d2 - d1) / d2, from 0 (a tie) to 1 (the second
	// shot's rules refuse the clip). Nil when only one shot takes part:
	// there is nothing to compare with.
	Confidence *float64 `json:"confidence"`
	// Candidates: the shots that match, nearest first, then the others.
	Candidates []Candidate `json:"candidates"`
}

// Detect guesses the shot of a clip among the given sets (only the sets of
// the clip's view take part). It refuses a clip with no clear view, and a
// clip whose view has no set (a *Rejection, "no_shot_offered").
func Detect(sets []Set, s pose.Sequence, hand Handedness) (Detection, error) {
	c, err := Prepare(s, hand)
	if err != nil {
		return Detection{}, err
	}
	d := Detection{View: c.View}
	for _, set := range sets {
		if set.View != c.View || len(set.Refs) == 0 {
			continue
		}
		d.Candidates = append(d.Candidates, candidate(set, c))
	}
	if len(d.Candidates) == 0 {
		return d, &Rejection{"no_shot_offered", fmt.Sprintf(
			"No shot filmed %s is offered yet: there are not enough pro references. Film from the other side or front if a shot is offered that way.", viewWords(c.View))}
	}
	sort.SliceStable(d.Candidates, func(i, j int) bool {
		a, b := d.Candidates[i].Distance, d.Candidates[j].Distance
		return a != nil && (b == nil || *a < *b)
	})
	if best := d.Candidates[0]; best.Distance != nil {
		d.Guess = best.Shot
		if len(d.Candidates) > 1 {
			// A second shot whose rules refuse the clip is infinitely far:
			// the confidence is 1.
			conf := 1.0
			if second := d.Candidates[1].Distance; second != nil {
				conf = 0
				if d1, d2 := *best.Distance, *second; d2 > 0 {
					conf = math.Round((d2-d1)/d2*100) / 100
				}
			}
			d.Confidence = &conf
		}
	}
	return d, nil
}

// candidate measures one set against the prepared clip.
func candidate(set Set, c Clip) Candidate {
	out := Candidate{Shot: set.Shot.Code}
	p, err := set.Shot.FindPhases(c)
	if err != nil {
		out.Reason, out.Message = reasonOf(err)
		return out
	}
	mine := detectFeatures(set.Shot, c, p)
	var dists []float64
	for _, r := range set.Refs {
		rc, err := Prepare(r.Seq, r.Handedness)
		if err != nil || rc.View != set.View {
			continue // a reference the set cannot use; the gate test catches it
		}
		rp, err := set.Shot.FindPhases(rc)
		if err != nil {
			continue
		}
		feat := detectFeatures(set.Shot, rc, rp)
		dist, err := dtw.Distance(mine, feat, radius(len(mine), len(feat)))
		if err != nil || dist.Cost < DuplicateBelow {
			continue // a near-duplicate of the clip is not compared with it
		}
		dists = append(dists, dist.Cost)
	}
	if len(dists) == 0 {
		out.Reason, out.Message = "matches_reference", "This clip is the same as the pro references of this shot."
		return out
	}
	sort.Float64s(dists)
	dists = dists[:min(DetectNearest, len(dists))]
	var sum float64
	for _, d := range dists {
		sum += d
	}
	mean := math.Round(sum/float64(len(dists))*10) / 10
	out.Distance = &mean
	return out
}

// DetectNearest is how many of a set's nearest references give its
// detection distance. With 1, a single odd reference could pull a set
// close; 2 was steadier on the live sets (75% of exact shots before shot
// groups, docs/learning/detection-groups.md).
const DetectNearest = 2

// DetectFollow is how long after contact, in seconds, a batting clip is
// compared in detection. A drive and a defence look alike up to contact;
// they differ after it (a follow-through, or the bat held still).
const DetectFollow = 0.3

func reasonOf(err error) (string, string) {
	var rj *Rejection
	if errors.As(err, &rj) {
		return rj.Reason, rj.Message
	}
	return "internal", err.Error()
}

// detectFeatures are the joint angles every shot shares, so distances to
// different sets compare: both knees, the right arm's elbow and its angle
// against the body (after mirroring: the bowling arm, or the batter's
// bottom-hand arm), and the trunk lean (side lean front-on), over the
// shot's window. The left arm is left out: it is the far arm in most
// side-on clips, and with it the pro bowlers were nearer the friend's
// indoor clips than each other (detection accuracy 3 of 6 instead of 5 of
// 6, docs/learning/06.md).
func detectFeatures(sh Shot, c Clip, p Phases) [][]float64 {
	from, to := window(sh, len(c.Frames), p)
	if sh.Discipline == Batting {
		to = min(len(c.Frames)-1, max(to, p.Frame(ContactPhase)+int(math.Round(DetectFollow*c.FPS))))
	}
	lean := TrunkLean
	if c.View == FrontOn {
		lean = SideLean
	}
	out := make([][]float64, 0, to-from+1)
	for f := from; f <= to; f++ {
		fr := c.Frames[f]
		front, back := frontLeg(c.View, fr)
		out = append(out, []float64{
			angleOrNaN(fr, front.hip, front.knee, front.ankle),
			angleOrNaN(fr, back.hip, back.knee, back.ankle),
			angleOrNaN(fr, RShoulder, RElbow, RWrist),
			angleOrNaN(fr, RElbow, RShoulder, RHip),
			metricOrNaN(c.View, fr, lean),
		})
	}
	return out
}

// HeldOut is one reference's line of the detection accuracy test.
type HeldOut struct {
	ID       string  `json:"id"`
	Player   string  `json:"player"`
	Shot     string  `json:"shot"`
	View     View    `json:"view"`
	Detected string  `json:"detected"` // empty: no shot matched
	Distance float64 `json:"distance"`
	Correct  bool    `json:"correct"`
	// Sets is how many sets took part (the reference's own set, without
	// it, and every other set of its view).
	Sets int `json:"sets"`
}

// DetectionLeaveOneOut is the detection accuracy test: each reference is
// taken out of its set and detected among all the sets of its view and
// its group (the athlete says the group before detection). It is
// correct when the guess is its own shot. A set needs 2 or more references
// to be tested (one is left in to be found); a set of one still takes
// part as a wrong answer for the others.
func DetectionLeaveOneOut(sets []Set) (results []HeldOut, accuracy float64) {
	correct := 0
	for i, set := range sets {
		if len(set.Refs) < 2 {
			continue
		}
		for k, r := range set.Refs {
			pool := make([]Set, 0, len(sets))
			for j, other := range sets {
				if j == i {
					other.Refs = slices.Concat(set.Refs[:k:k], set.Refs[k+1:])
				}
				if other.View == set.View && other.Shot.Group() == set.Shot.Group() && len(other.Refs) > 0 {
					pool = append(pool, other)
				}
			}
			h := HeldOut{ID: r.ID, Player: r.Player, Shot: set.Shot.Code, View: set.View, Sets: len(pool)}
			if d, err := Detect(pool, r.Seq, r.Handedness); err == nil && d.Guess != "" {
				h.Detected, h.Distance = d.Guess, *d.Candidates[0].Distance
				h.Correct = d.Guess == set.Shot.Code
			}
			if h.Correct {
				correct++
			}
			results = append(results, h)
		}
	}
	if len(results) > 0 {
		accuracy = float64(correct) / float64(len(results))
	}
	return results, accuracy
}
