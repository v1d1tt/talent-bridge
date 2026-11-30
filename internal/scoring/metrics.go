package scoring

import "math"

// Metric names (GLOSSARY: metric). The definitions follow PoseForge (S. S.
// Dash and A. Narechania, "PoseForge: Editable Pose Analytics for
// AI-Assisted Sports Coaching", arXiv 2608.05971, 2026), Table 2. PoseForge
// grades batting; the joint definitions carry over to bowling unchanged.
// It has no bowling phases and no rule for its batting phases, so the
// phases where each metric is read are ours (docs/learning/05.md, 06.md).
// No PoseForge code is used.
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
	// Front-on, the run goes along the line of sight: the depth gap.
	StrideLength = "stride_length"
	// StanceWidth: the same ankle gap at the batter's stance (PoseForge
	// "Stance Width"), in torso lengths.
	StanceWidth = "stance_width"
	// FrontElbow: shoulder-elbow-wrist angle of the batter's front arm
	// (PoseForge "Front Elbow Angle"). 180 = straight.
	FrontElbow = "front_elbow"
	// HeadPosition: the nose's offset from the hip midpoint (PoseForge
	// "Head Position"), in torso lengths. Side-on: along the run, positive
	// toward the batter (or the bowler). Front-on: to the side, positive
	// toward the front shoulder (batting) or the non-bowling side.
	HeadPosition = "head_position"
	// SideLean: front-on only. The hip-to-shoulder line against the
	// vertical, seen from the front (PoseForge "Trunk Inclination" in the
	// frontal plane), positive toward the front shoulder (batting) or the
	// non-bowling side (a bowler "falling away").
	SideLean = "side_lean"
	// ArmAngle: front-on bowling only. The bowling arm (shoulder to wrist)
	// against the vertical, seen from the front. 0 = straight up.
	ArmAngle = "arm_angle"
)

// MetricNames in sheet column order (a sheet uses the ones its cells read).
var MetricNames = []string{FrontKnee, FrontElbow, BowlingElbow, ArmAngle, TrunkLean, SideLean, HeadPosition, HipShoulderSeparation, StanceWidth, StrideLength}

// Cell is one measured cell of the sheet: a metric at a phase.
type Cell struct {
	Phase, Metric string
	// Tolerance: how far outside the reference range a value may be before
	// it is a fault (degrees, or torso lengths for stride).
	Tolerance float64
	// Weight: how much a fault here counts, for ranking and the score.
	Weight float64
}

// BowlingSideOn is the side-on bowling sheet (slice 5). A metric is read
// only at the phases where coaches judge it; the others are left blank.
// Tolerances are about twice the noise of MediaPipe's 2D joints on real
// clips; weights favour the front leg at release (the "braced front knee")
// and play down the hip-shoulder separation, which needs MediaPipe's rough
// depth.
var BowlingSideOn = []Cell{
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

// BowlingFrontOn is the front-on bowling sheet: what a camera behind the
// stumps shows well. Side lean at release ("falling away") and the arm's
// angle from the vertical are the classic front-on checks; the head should
// stay over the hips. The front knee shows only in the frontal plane here,
// so it weighs less than side-on.
var BowlingFrontOn = []Cell{
	{BackFootContact, SideLean, 8, 1},
	{BackFootContact, HeadPosition, 0.3, 1},
	{FrontFootContact, SideLean, 8, 1},
	{FrontFootContact, FrontKnee, 10, 0.5},
	{FrontFootContact, HeadPosition, 0.3, 1},
	{ReleasePhase, SideLean, 8, 1.5},
	{ReleasePhase, ArmAngle, 10, 1},
	{ReleasePhase, FrontKnee, 10, 0.5},
	{ReleasePhase, HeadPosition, 0.3, 1},
}

// BattingSideOn is the side-on batting sheet, from PoseForge's metrics:
// the stance, the stride (length, front knee, balance) and the position
// at contact (front knee, front elbow, head, shoulders against hips). The
// front knee at contact weighs most, as the front knee at release does for
// a bowler.
var BattingSideOn = []Cell{
	{StancePhase, StanceWidth, 0.3, 1},
	{StancePhase, TrunkLean, 8, 1},
	{StancePhase, HeadPosition, 0.3, 0.5},
	{StridePhase, StrideLength, 0.3, 1},
	{StridePhase, FrontKnee, 10, 1},
	{StridePhase, TrunkLean, 8, 1},
	{StridePhase, HeadPosition, 0.3, 1},
	{ContactPhase, FrontKnee, 10, 1.5},
	{ContactPhase, FrontElbow, 15, 1},
	{ContactPhase, TrunkLean, 8, 1},
	{ContactPhase, HeadPosition, 0.3, 1},
	{ContactPhase, HipShoulderSeparation, 15, 0.5},
}

// BattingFrontOn is the front-on batting sheet. A camera behind the
// bowler's arm shows the head and the balance best (PoseForge's Head
// Position is a sideways measure); the stride runs along the line of sight,
// and the knee and elbow show only in the frontal plane, so they weigh less.
var BattingFrontOn = []Cell{
	{StancePhase, HeadPosition, 0.3, 1},
	{StancePhase, SideLean, 8, 1},
	{StridePhase, StrideLength, 0.4, 0.5},
	{StridePhase, FrontKnee, 10, 0.5},
	{StridePhase, HeadPosition, 0.3, 1},
	{StridePhase, SideLean, 8, 1},
	{ContactPhase, HeadPosition, 0.3, 1.5},
	{ContactPhase, FrontElbow, 15, 0.5},
	{ContactPhase, SideLean, 8, 1},
	{ContactPhase, FrontKnee, 10, 0.5},
}

// Cells is the shot's sheet in a view.
func (s Shot) Cells(v View) []Cell {
	switch {
	case s.Discipline == Bowling && v == SideOn:
		return BowlingSideOn
	case s.Discipline == Bowling:
		return BowlingFrontOn
	case v == SideOn:
		return BattingSideOn
	default:
		return BattingFrontOn
	}
}

// IsLength reports whether a metric is a distance in torso lengths (shown
// to 0.1) rather than an angle in degrees (shown whole).
func IsLength(metric string) bool {
	return metric == StrideLength || metric == StanceWidth || metric == HeadPosition
}

// Columns are the metrics a sheet reads, in MetricNames order.
func Columns(cells []Cell) []string {
	var out []string
	for _, m := range MetricNames {
		for _, c := range cells {
			if c.Metric == m {
				out = append(out, m)
				break
			}
		}
	}
	return out
}

// Value is one cell's value. Seen is false when a landmark the metric
// needs is not seen in the phase's frame: the cell is "not measured".
type Value struct {
	Phase  string  `json:"phase"`
	Metric string  `json:"metric"`
	Value  float64 `json:"value"`
	Seen   bool    `json:"seen"`
}

// Measure reads every cell of a sheet at its phase.
func Measure(c Clip, p Phases, cells []Cell) []Value {
	out := make([]Value, 0, len(cells))
	for _, cell := range cells {
		v, ok := metric(c.View, c.Frames[p.Frame(cell.Phase)], cell.Metric)
		out = append(out, Value{Phase: cell.Phase, Metric: cell.Metric, Value: v, Seen: ok})
	}
	return out
}

// metric computes one metric in one frame of a clip filmed in view. ok is
// false when a landmark it needs is not seen.
func metric(view View, fr Frame, name string) (v float64, ok bool) {
	need := func(ls ...int) bool {
		for _, l := range ls {
			if !fr[l].Seen {
				return false
			}
		}
		return true
	}
	front, back := frontLeg(view, fr)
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
	case StrideLength, StanceWidth:
		if view == FrontOn {
			return math.Abs(fr[LAnkle].D - fr[RAnkle].D), need(LAnkle, RAnkle)
		}
		return math.Abs(fr[front.ankle].X - fr[back.ankle].X), need(LAnkle, RAnkle)
	case FrontElbow:
		return angle(fr[LShoulder], fr[LElbow], fr[LWrist]), need(LShoulder, LElbow, LWrist)
	case HeadPosition:
		if view == FrontOn {
			return fr[Nose].X * side(fr), need(Nose, LHip, RHip)
		}
		return fr[Nose].X, need(Nose)
	case SideLean:
		dx := (fr[LShoulder].X + fr[RShoulder].X - fr[LHip].X - fr[RHip].X) / 2
		dy := (fr[LShoulder].Y + fr[RShoulder].Y - fr[LHip].Y - fr[RHip].Y) / 2
		return deg(math.Atan2(dx*side(fr), -dy)), need(LShoulder, RShoulder, LHip, RHip)
	case ArmAngle:
		return deg(math.Abs(math.Atan2(fr[RWrist].X-fr[RShoulder].X, fr[RShoulder].Y-fr[RWrist].Y))), need(RShoulder, RWrist)
	}
	return 0, false
}

// side is +1 when the left hip is toward +x in the picture, -1 otherwise:
// it turns a sideways x into "toward the left side of the body" (after
// mirroring: the batter's front shoulder, the bowler's non-bowling side),
// whichever end the camera films from.
func side(fr Frame) float64 {
	if fr[LHip].X < fr[RHip].X {
		return -1
	}
	return 1
}

type leg struct{ hip, knee, ankle int }

// frontLeg returns the leg whose ankle is ahead (toward +x side-on, ahead
// in depth front-on) in this frame, then the other. MediaPipe can swap left
// and right legs in side-on clips, so the front leg is found by position,
// not by name.
func frontLeg(view View, fr Frame) (front, back leg) {
	l, r := leg{LHip, LKnee, LAnkle}, leg{RHip, RKnee, RAnkle}
	ahead := fr[RAnkle].X > fr[LAnkle].X
	if view == FrontOn {
		ahead = fr[RAnkle].D > fr[LAnkle].D
	}
	if ahead {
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
