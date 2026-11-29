package scoring

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/v1d1tt/talent-bridge/internal/dtw"
	"github.com/v1d1tt/talent-bridge/internal/pose"
)

// Reference is one pro reference of the set (browser references only, ADR 0008).
type Reference struct {
	ID         string
	Player     string
	Handedness Handedness
	Seq        pose.Sequence
}

// The score formula (ADR 0002), in one place:
//
//	closeness = 100 * e^(-cost / Tau)
//	penalty   = sum over faults of PointsPerFault * weight * min(size, MaxSize)
//	score     = round(closeness - penalty), kept in 0..100
//
// cost is the DTW distance to the closest pro: the mean difference of the
// joint angles per aligned frame, in degrees. Tau sets how fast closeness
// falls: 10 degrees off on average gives 67, 25 degrees gives 37. A fault
// of size 1 (just over its tolerance) at weight 1 costs 5 points; the cap
// keeps one wild value (a mis-tracked joint) from wiping out the score.
const (
	Tau            = 25.0
	PointsPerFault = 5.0
	MaxSize        = 3.0
)

// GateThreshold: in the leave-one-pro-out test every reference must score
// at least this against the others of its set. With the 3 side-on fast
// bowling references the scores were 57, 36 and 26 (docs/learning/05.md):
// pros differ from each other by 13-16 degrees per aligned frame, and with
// only two other pros a reference range is narrow, so real differences
// between pros become faults. The threshold is set just under the lowest
// pro (approved by the owner on 2026-11-29); more references widen the
// ranges and should let it rise.
const GateThreshold = 25

// MinReferences: a shot + view needs this many references for a gate.
const MinReferences = 3

// Fault is a cell out of the reference range by more than its tolerance.
type Fault struct {
	Phase  string  `json:"phase"`
	Metric string  `json:"metric"`
	Value  float64 `json:"value"`
	Lo     float64 `json:"lo"`
	Hi     float64 `json:"hi"`
	// Size is how far outside the range, in tolerances (1.5 = one and a
	// half tolerances outside).
	Size   float64 `json:"size"`
	Weight float64 `json:"weight"`
}

// Mark is one cell of the result sheet.
type Mark struct {
	Value
	// Ranged is false when no reference has this cell measured: there is
	// nothing to compare with.
	Ranged bool    `json:"ranged"`
	Lo     float64 `json:"lo"`
	Hi     float64 `json:"hi"`
	Fault  bool    `json:"fault"`
}

// Match is one pro reference and its DTW distance to the clip.
type Match struct {
	ID     string  `json:"id"`
	Player string  `json:"player"`
	Cost   float64 `json:"cost"`
	// Phases are the reference's own phase frames (for the skeleton plate).
	Phases Phases `json:"phases"`
}

// Result is a scored clip.
type Result struct {
	Score   int     `json:"score"`
	View    View    `json:"view"`
	Phases  Phases  `json:"phases"`
	Closest Match   `json:"closest"`
	Matches []Match `json:"matches"` // every reference, closest first
	Sheet   []Mark  `json:"sheet"`   // in Cells order
	Faults  []Fault `json:"faults"`  // biggest first: size x weight
	Plate   []Plate `json:"plate"`   // one per phase, in PhaseNames order
}

// Skeleton is the 33 landmarks of one frame, normalised (hips at 0, 0,
// torso lengths, run toward +x), as [x, y, seen] with seen 1 or 0.
// Values are rounded to 0.001 torso lengths.
type Skeleton [33][3]float64

// Plate is the skeleton plate of one phase: the athlete and the closest
// pro, each at their own frame of that phase.
type Plate struct {
	Phase   string   `json:"phase"`
	Athlete Skeleton `json:"athlete"`
	Pro     Skeleton `json:"pro"`
}

func skeleton(fr Frame) Skeleton {
	var s Skeleton
	for l, p := range fr {
		seen := 0.0
		if p.Seen {
			seen = 1
		}
		s[l] = [3]float64{math.Round(p.X*1000) / 1000, math.Round(p.Y*1000) / 1000, seen}
	}
	return s
}

// Total is the score formula.
func Total(cost float64, faults []Fault) int {
	s := 100 * math.Exp(-cost/Tau)
	for _, f := range faults {
		s -= PointsPerFault * f.Weight * min(f.Size, MaxSize)
	}
	return int(math.Round(min(max(s, 0), 100)))
}

// prepared is a clip with its phases, sheet values and DTW features.
type prepared struct {
	clip     Clip
	phases   Phases
	values   []Value
	features [][]float64
}

func prepare(s pose.Sequence, hand Handedness) (prepared, error) {
	c, err := Prepare(s, hand)
	if err != nil {
		return prepared{}, err
	}
	if c.View != SideOn {
		return prepared{clip: c}, &Rejection{"view_not_scored", "This clip is filmed front-on. Fast bowling is scored side-on only for now: film again from the side, at right angles to the pitch."}
	}
	p, err := FindPhases(c)
	if err != nil {
		return prepared{}, err
	}
	return prepared{clip: c, phases: p, values: Measure(c, p), features: features(c, p)}, nil
}

// FastBowling scores one fast bowling clip against a reference set of the
// same view (side-on). It refuses a clip with no clear view, the wrong
// view or no delivery (a *Rejection).
func FastBowling(s pose.Sequence, hand Handedness, refs []Reference) (Result, error) {
	if len(refs) == 0 {
		return Result{}, fmt.Errorf("scoring: no references")
	}
	a, err := prepare(s, hand)
	if err != nil {
		return Result{}, err
	}
	pros := make([]prepared, len(refs))
	for i, r := range refs {
		if pros[i], err = prepare(r.Seq, r.Handedness); err != nil {
			return Result{}, fmt.Errorf("scoring: reference %s (%s): %w", r.ID, r.Player, err)
		}
	}

	res := Result{View: a.clip.View, Phases: a.phases}
	for i, p := range pros {
		d, err := dtw.Distance(a.features, p.features, radius(len(a.features), len(p.features)))
		if err != nil {
			return Result{}, err
		}
		res.Matches = append(res.Matches, Match{ID: refs[i].ID, Player: refs[i].Player, Cost: d.Cost, Phases: p.phases})
	}
	order := make([]int, len(pros))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return res.Matches[order[i]].Cost < res.Matches[order[j]].Cost })
	closest := pros[order[0]]
	sorted := make([]Match, len(order))
	for i, k := range order {
		sorted[i] = res.Matches[k]
	}
	res.Matches, res.Closest = sorted, sorted[0]
	for _, ph := range PhaseNames {
		res.Plate = append(res.Plate, Plate{Phase: ph,
			Athlete: skeleton(a.clip.Frames[a.phases.Frame(ph)]),
			Pro:     skeleton(closest.clip.Frames[closest.phases.Frame(ph)])})
	}

	for k, cell := range Cells {
		v := a.values[k]
		m := Mark{Value: v}
		var lo, hi = math.Inf(1), math.Inf(-1)
		for _, p := range pros {
			if pv := p.values[k]; pv.Seen {
				lo, hi = min(lo, pv.Value), max(hi, pv.Value)
			}
		}
		if !math.IsInf(lo, 1) {
			m.Ranged, m.Lo, m.Hi = true, lo, hi
		}
		if v.Seen && m.Ranged {
			if out := max(lo-v.Value, v.Value-hi, 0); out > cell.Tolerance {
				m.Fault = true
				res.Faults = append(res.Faults, Fault{Phase: cell.Phase, Metric: cell.Metric, Value: v.Value,
					Lo: lo, Hi: hi, Size: out / cell.Tolerance, Weight: cell.Weight})
			}
		}
		res.Sheet = append(res.Sheet, m)
	}
	sort.SliceStable(res.Faults, func(i, j int) bool {
		return res.Faults[i].Size*res.Faults[i].Weight > res.Faults[j].Size*res.Faults[j].Weight
	})
	res.Score = Total(res.Closest.Cost, res.Faults)
	return res, nil
}

// radius is the Sakoe-Chiba band: 10% of the longer window, at least 3
// frames. The windows start and end at the same phases, so a good match
// stays near the scaled diagonal; 10% leaves room for a quicker or slower
// part of the action without letting one frame stand for a whole phase.
func radius(n, m int) int { return max(3, int(math.Ceil(0.1*float64(max(n, m))))) }

// features are the joint angles of each frame of the delivery window, from
// half the gather-to-landing time before back-foot contact to half the
// landing-to-release time after release: front knee, back knee, bowling
// elbow, bowling arm against the body, trunk lean. NaN marks a hidden
// joint. The non-bowling arm is left out: it is the far arm in most
// side-on clips, often hidden or swapped by MediaPipe, and on the
// references it differed by 32-65 degrees between pros, more than all the
// other angles together (docs/learning/05.md).
func features(c Clip, p Phases) [][]float64 {
	from := max(0, p.BackFootContact-(p.FrontFootContact-p.BackFootContact)/2)
	to := min(len(c.Frames)-1, p.Release+(p.Release-p.FrontFootContact)/2)
	out := make([][]float64, 0, to-from+1)
	for f := from; f <= to; f++ {
		fr := c.Frames[f]
		front, back := frontLeg(fr)
		v := []float64{
			angleOrNaN(fr, front.hip, front.knee, front.ankle),
			angleOrNaN(fr, back.hip, back.knee, back.ankle),
			angleOrNaN(fr, RShoulder, RElbow, RWrist),
			angleOrNaN(fr, RElbow, RShoulder, RHip), // bowling arm against the body
		}
		lean, ok := metric(fr, TrunkLean)
		if !ok {
			lean = math.NaN()
		}
		out = append(out, append(v, lean))
	}
	return out
}

func angleOrNaN(fr Frame, a, b, c int) float64 {
	if !fr[a].Seen || !fr[b].Seen || !fr[c].Seen {
		return math.NaN()
	}
	return angle(fr[a], fr[b], fr[c])
}

// LOPO is one reference's leave-one-pro-out result.
type LOPO struct {
	ID            string `json:"id"`
	Player        string `json:"player"`
	Score         int    `json:"score"`
	ClosestPlayer string `json:"closest_player"`
	Cost          float64
	Faults        int `json:"faults"`
}

// LeaveOneOut scores each reference against the others of its set.
func LeaveOneOut(refs []Reference) ([]LOPO, error) {
	out := make([]LOPO, 0, len(refs))
	for i, r := range refs {
		others := slices.Concat(refs[:i:i], refs[i+1:])
		res, err := FastBowling(r.Seq, r.Handedness, others)
		if err != nil {
			return nil, fmt.Errorf("scoring: leave out %s (%s): %w", r.ID, r.Player, err)
		}
		out = append(out, LOPO{ID: r.ID, Player: r.Player, Score: res.Score,
			ClosestPlayer: res.Closest.Player, Cost: res.Closest.Cost, Faults: len(res.Faults)})
	}
	return out, nil
}

// GatePasses reports whether a set passes the gate: enough references, and
// every one reaches the threshold against the others.
func GatePasses(results []LOPO) bool {
	if len(results) < MinReferences {
		return false
	}
	for _, r := range results {
		if r.Score < GateThreshold {
			return false
		}
	}
	return true
}
