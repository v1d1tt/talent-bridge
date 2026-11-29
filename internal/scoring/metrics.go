package scoring

import "math"

// Metric names (GLOSSARY: metric). The definitions follow PoseForge (S. S.
// Dash and A. Narechania, "PoseForge: Editable Pose Analytics for
// AI-Assisted Sports Coaching", arXiv 2608.05971, 2026), Table 2. PoseForge
// grades batting; the joint definitions carry over to bowling unchanged.
// It has no bowling phases, so the phases where each metric is read are
// ours (docs/learning/05.md). No PoseForge code is used.
const (
	// FrontKnee: hip-knee-ankle angle of the front leg (PoseForge "Front
	// Knee Angle"). 180 = straight. The front leg is the leg whose ankle
	// is ahead in that frame.
	FrontKnee = "front_knee"
	// BowlingElbow: shoulder-elbow-wrist angle of the bowling arm (the
	// PoseForge "Front Elbow Angle" definition, on the bowling arm).
	BowlingElbow = "bowling_elbow"
	// TrunkLean: angle of the hip-midpoint-to-shoulder-midpoint line from
	// the vertical (PoseForge "Trunk Inclination"), positive when the
	// shoulders are ahead of the hips (toward the batter).
	TrunkLean = "trunk_lean"
	// HipShoulderSeparation: angle between the shoulder line and the hip
	// line, seen from above (PoseForge "Shoulder Rotation"), from
	// MediaPipe's world x and z. 0 to 90 degrees.
	HipShoulderSeparation = "hip_shoulder_separation"
	// StrideLength: distance along the run between the ankles (PoseForge
	// "Stride Length"), in torso lengths, not body heights (ADR 0002).
	StrideLength = "stride_length"
)

// MetricNames in sheet column order.
var MetricNames = []string{FrontKnee, BowlingElbow, TrunkLean, HipShoulderSeparation, StrideLength}

// Cell is one measured cell of the sheet: a metric at a phase.
type Cell struct {
	Phase, Metric string
	// Tolerance: how far outside the reference range a value may be before
	// it is a fault (degrees, or torso lengths for stride).
	Tolerance float64
	// Weight: how much a fault here counts, for ranking and the score.
	Weight float64
}

// Cells are the cells of the fast bowling sheet. A metric is read only at
// the phases where coaches judge it; the others are left blank. Tolerances
// are about twice the noise of MediaPipe's 2D joints on real clips; weights
// favour the front leg at release (the "braced front knee") and play down
// the hip-shoulder separation, which needs MediaPipe's rough depth.
var Cells = []Cell{
	{BackFootContact, TrunkLean, 8, 1},
	{BackFootContact, HipShoulderSeparation, 15, 0.5},
	{FrontFootContact, FrontKnee, 10, 1},
	{FrontFootContact, BowlingElbow, 15, 0.5},
	{FrontFootContact, TrunkLean, 8, 1},
	{FrontFootContact, HipShoulderSeparation, 15, 0.5},
	{FrontFootContact, StrideLength, 0.3, 1},
	{ReleasePhase, FrontKnee, 10, 1.5},
	{ReleasePhase, BowlingElbow, 10, 1},
	{ReleasePhase, TrunkLean, 8, 1},
}

// Value is one cell's value. Seen is false when a landmark the metric
// needs is not seen in the phase's frame: the cell is "not measured".
type Value struct {
	Phase  string  `json:"phase"`
	Metric string  `json:"metric"`
	Value  float64 `json:"value"`
	Seen   bool    `json:"seen"`
}

// Measure reads every cell of the sheet at its phase.
func Measure(c Clip, p Phases) []Value {
	out := make([]Value, 0, len(Cells))
	for _, cell := range Cells {
		v, ok := metric(c.Frames[p.Frame(cell.Phase)], cell.Metric)
		out = append(out, Value{Phase: cell.Phase, Metric: cell.Metric, Value: v, Seen: ok})
	}
	return out
}

// metric computes one metric in one frame. ok is false when a landmark it
// needs is not seen.
func metric(fr Frame, name string) (v float64, ok bool) {
	need := func(ls ...int) bool {
		for _, l := range ls {
			if !fr[l].Seen {
				return false
			}
		}
		return true
	}
	front, back := frontLeg(fr)
	switch name {
	case FrontKnee:
		return angle(fr[front.hip], fr[front.knee], fr[front.ankle]), need(front.hip, front.knee, front.ankle)
	case BowlingElbow:
		return angle(fr[RShoulder], fr[RElbow], fr[RWrist]), need(RShoulder, RElbow, RWrist)
	case TrunkLean:
		dx := (fr[LShoulder].X + fr[RShoulder].X - fr[LHip].X - fr[RHip].X) / 2
		dy := (fr[LShoulder].Y + fr[RShoulder].Y - fr[LHip].Y - fr[RHip].Y) / 2
		return deg(math.Atan2(dx, -dy)), need(LShoulder, RShoulder, LHip, RHip)
	case HipShoulderSeparation:
		s := math.Atan2(fr[RShoulder].WZ-fr[LShoulder].WZ, fr[RShoulder].WX-fr[LShoulder].WX)
		h := math.Atan2(fr[RHip].WZ-fr[LHip].WZ, fr[RHip].WX-fr[LHip].WX)
		d := math.Abs(deg(s - h))
		d = math.Mod(d, 180) // a line has no direction: fold into 0..90
		if d > 90 {
			d = 180 - d
		}
		return d, need(LShoulder, RShoulder, LHip, RHip)
	case StrideLength:
		return math.Abs(fr[front.ankle].X - fr[back.ankle].X), need(LAnkle, RAnkle)
	}
	return 0, false
}

type leg struct{ hip, knee, ankle int }

// frontLeg returns the leg whose ankle is ahead (toward +x) in this frame,
// then the other. MediaPipe can swap left and right legs in side-on clips,
// so the front leg is found by position, not by name.
func frontLeg(fr Frame) (front, back leg) {
	l, r := leg{LHip, LKnee, LAnkle}, leg{RHip, RKnee, RAnkle}
	if fr[RAnkle].X > fr[LAnkle].X {
		return r, l
	}
	return l, r
}

// angle at b between the lines to a and c, in degrees (0 to 180).
func angle(a, b, c Point) float64 {
	ux, uy, vx, vy := a.X-b.X, a.Y-b.Y, c.X-b.X, c.Y-b.Y
	return deg(math.Abs(math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)))
}

func deg(rad float64) float64 { return rad * 180 / math.Pi }
