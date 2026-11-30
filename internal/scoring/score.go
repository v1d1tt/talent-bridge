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
	Shot    string  `json:"shot"`
	View    View    `json:"view"`
	Phases  Phases  `json:"phases"`
	Closest Match   `json:"closest"`
	Matches []Match `json:"matches"` // every reference compared, closest first
	// Excluded are the references left out as near-duplicates of the clip
	// (DuplicateBelow): the clip is one of them.
	Excluded []Match `json:"excluded,omitempty"`
	Sheet    []Mark  `json:"sheet"`  // in the order of the shot's cells
	Faults   []Fault `json:"faults"` // biggest first: size x weight
	Plate    []Plate `json:"plate"`  // one per phase, in the shot's phase order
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

// DuplicateBelow: a reference closer than this to a clip (mean joint-angle
// difference per aligned frame, degrees) is a near-duplicate: the clip is
// that reference, or a copy of its video. It is left out of the clip's
// comparison, so a pro clip scores against the other pros instead of 100
// against itself (ADR 0010). The same clip read twice by the pose model
// differs by under 1 degree; two pros of one set differ by 13-16 degrees
// (docs/learning/05.md).
const DuplicateBelow = 2.0

// Set is the reference set of one shot + view.
type Set struct {
	Shot Shot
	View View
	Refs []Reference
}

// prepared is a clip with its phases, sheet values and DTW features.
type prepared struct {
	clip     Clip
	phases   Phases
	values   []Value
	features [][]float64
}

// prepare reads a clip with the shot's rules. A clip in another view than
// want is refused.
func prepare(sh Shot, want View, s pose.Sequence, hand Handedness) (prepared, error) {
	c, err := Prepare(s, hand)
	if err != nil {
		return prepared{}, err
	}
	if c.View != want {
		return prepared{clip: c}, &Rejection{"view_not_scored", fmt.Sprintf(
			"This clip is filmed %s, but this reference set is %s. Film again %s, or choose a shot that is offered %s.",
			viewWords(c.View), viewWords(want), viewWords(want), viewWords(c.View))}
	}
	p, err := sh.FindPhases(c)
	if err != nil {
		return prepared{}, err
	}
	return prepared{clip: c, phases: p, values: Measure(c, p, sh.Cells(c.View)), features: features(sh, c, p)}, nil
}

func viewWords(v View) string {
	if v == FrontOn {
		return "front-on"
	}
	return "side-on"
}

// Score scores one clip against a reference set. It refuses a clip with no
// clear view, another view than the set's, or no phases (a *Rejection).
// References that are near-duplicates of the clip are left out and listed
// in Result.Excluded.
func Score(set Set, s pose.Sequence, hand Handedness) (Result, error) {
	if len(set.Refs) == 0 {
		return Result{}, fmt.Errorf("scoring: no references")
	}
	a, err := prepare(set.Shot, set.View, s, hand)
	if err != nil {
		return Result{}, err
	}
	pros := make([]prepared, len(set.Refs))
	for i, r := range set.Refs {
		if pros[i], err = prepare(set.Shot, set.View, r.Seq, r.Handedness); err != nil {
			return Result{}, fmt.Errorf("scoring: reference %s (%s): %w", r.ID, r.Player, err)
		}
	}

	res := Result{Shot: set.Shot.Code, View: a.clip.View, Phases: a.phases}
	var kept []prepared
	for i, p := range pros {
		d, err := dtw.Distance(a.features, p.features, radius(len(a.features), len(p.features)))
		if err != nil {
			return Result{}, err
		}
		m := Match{ID: set.Refs[i].ID, Player: set.Refs[i].Player, Cost: d.Cost, Phases: p.phases}
		if d.Cost < DuplicateBelow {
			res.Excluded = append(res.Excluded, m)
			continue
		}
		res.Matches = append(res.Matches, m)
		kept = append(kept, p)
	}
	if len(kept) == 0 {
		return Result{}, &Rejection{"matches_reference", "This clip is the same as the pro references of this shot, so there is no other pro to compare it with."}
	}
	order := make([]int, len(kept))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool { return res.Matches[order[i]].Cost < res.Matches[order[j]].Cost })
	closest := kept[order[0]]
	sorted := make([]Match, len(order))
	for i, k := range order {
		sorted[i] = res.Matches[k]
	}
	res.Matches, res.Closest = sorted, sorted[0]
	for _, ph := range set.Shot.PhaseNames() {
		res.Plate = append(res.Plate, Plate{Phase: ph,
			Athlete: skeleton(a.clip.Frames[a.phases.Frame(ph)]),
			Pro:     skeleton(closest.clip.Frames[closest.phases.Frame(ph)])})
	}

	for k, cell := range set.Shot.Cells(set.View) {
		v := a.values[k]
		m := Mark{Value: v}
		var lo, hi = math.Inf(1), math.Inf(-1)
		for _, p := range kept {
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

// window is the stretch of frames DTW compares: from half a phase before
// the first phase to half a phase after the last.
//
// Bowling: from half the gather-to-landing time before back-foot contact
// to half the landing-to-release time after release. Batting: from half
// the stance-to-stride time before the stance to half the stride-to-contact
// time after contact (at least 3 frames), so the follow-through starts in
// the window.
func window(sh Shot, n int, p Phases) (from, to int) {
	names := sh.PhaseNames()
	first, mid, last := p.Frame(names[0]), p.Frame(names[1]), p.Frame(names[2])
	if sh.Discipline == Batting {
		return max(0, first-(mid-first)/2), min(n-1, last+max(3, (last-mid)/2))
	}
	return max(0, first-(mid-first)/2), min(n-1, last+(last-mid)/2)
}

// features are the joint angles of each frame of the window. NaN marks a
// hidden joint.
//
// Bowling side-on (slice 5, unchanged): front knee, back knee, bowling
// elbow, bowling arm against the body, trunk lean. The non-bowling arm is
// left out: it is the far arm in most side-on clips, often hidden or
// swapped by MediaPipe, and on the references it differed by 32-65
// degrees between pros, more than all the other angles together
// (docs/learning/05.md). Bowling front-on: the same, with the side lean
// for the trunk lean. Batting: both knees, both elbows (both hands hold
// the bat), the front arm against the body, and the trunk lean (side lean
// front-on).
func features(sh Shot, c Clip, p Phases) [][]float64 {
	from, to := window(sh, len(c.Frames), p)
	out := make([][]float64, 0, to-from+1)
	lean := TrunkLean
	if c.View == FrontOn {
		lean = SideLean
	}
	for f := from; f <= to; f++ {
		fr := c.Frames[f]
		front, back := frontLeg(c.View, fr)
		v := []float64{
			angleOrNaN(fr, front.hip, front.knee, front.ankle),
			angleOrNaN(fr, back.hip, back.knee, back.ankle),
		}
		if sh.Discipline == Bowling {
			v = append(v,
				angleOrNaN(fr, RShoulder, RElbow, RWrist),
				angleOrNaN(fr, RElbow, RShoulder, RHip)) // bowling arm against the body
		} else {
			v = append(v,
				angleOrNaN(fr, LShoulder, LElbow, LWrist),
				angleOrNaN(fr, RShoulder, RElbow, RWrist),
				angleOrNaN(fr, LElbow, LShoulder, LHip)) // front arm against the body
		}
		out = append(out, append(v, metricOrNaN(c.View, fr, lean)))
	}
	return out
}

func metricOrNaN(view View, fr Frame, name string) float64 {
	v, ok := metric(view, fr, name)
	if !ok {
		return math.NaN()
	}
	return v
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

// LeaveOneOut scores each reference against the others of its set. A
// copy of a reference in the same set is a near-duplicate, so it is left
// out too, and each reference must still be compared with at least
// MinReferences - 1 others: "3 references" means 3 different clips, so
// copies of one video never open a gate.
func LeaveOneOut(set Set) ([]LOPO, error) {
	refs := set.Refs
	out := make([]LOPO, 0, len(refs))
	for i, r := range refs {
		others := Set{Shot: set.Shot, View: set.View, Refs: slices.Concat(refs[:i:i], refs[i+1:])}
		res, err := Score(others, r.Seq, r.Handedness)
		if err != nil {
			return nil, fmt.Errorf("scoring: leave out %s (%s): %w", r.ID, r.Player, err)
		}
		if len(res.Matches) < MinReferences-1 {
			return nil, fmt.Errorf("scoring: leave out %s (%s): only %d other distinct references (the rest are copies of it), want %d",
				r.ID, r.Player, len(res.Matches), MinReferences-1)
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
