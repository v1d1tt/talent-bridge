package scoring

import (
	"fmt"
	"math"
)

// Phase names (GLOSSARY): the key moments of a shot.
const (
	BackFootContact  = "back_foot_contact"
	FrontFootContact = "front_foot_contact"
	ReleasePhase     = "release"

	StancePhase  = "stance"
	StridePhase  = "stride"
	ContactPhase = "contact"
)

// BowlingPhases and BattingPhases are the phases in time order.
var (
	BowlingPhases = []string{BackFootContact, FrontFootContact, ReleasePhase}
	BattingPhases = []string{StancePhase, StridePhase, ContactPhase}
)

// Phases holds the frame of each key moment, by phase name. As JSON it is
// an object, for example {"back_foot_contact": 53, "front_foot_contact":
// 79, "release": 100}.
type Phases map[string]int

// Frame returns the frame of a phase by name.
func (p Phases) Frame(name string) int { return p[name] }

// FindPhases finds the shot's phases in a prepared clip, with the rules of
// its discipline and the clip's view. A clip where they are not found is
// refused (a *Rejection) with how to film again.
func (s Shot) FindPhases(c Clip) (Phases, error) {
	if s.Discipline == Batting {
		return battingPhases(c, s.contact)
	}
	if c.View == FrontOn {
		return bowlingFrontOn(c)
	}
	return bowlingSideOn(c, s.minStride)
}

// forward is a landmark's position along the run (bowling) or toward the
// bowler (batting), in torso lengths: X in a side-on clip, the depth D in a
// front-on clip.
func forward(c Clip, p Point) float64 {
	if c.View == FrontOn {
		return p.D
	}
	return p.X
}

// The phase rules. Every distance is in torso lengths and every rule uses
// positions inside one frame (the feet gap, a foot's height, the wrist's
// height above the shoulders), so a panning camera, a slow-motion replay
// or repeated frames do not change them. docs/learning/05.md shows how
// each rule was checked against the frames of the reference videos.
const (
	// MinStride: a stride (run-up, delivery or follow-through) puts the
	// feet at least this far apart.
	MinStride = 1.5
	// ArmUp: the bowling arm points straight up when the wrist is this far
	// above the bowling shoulder, less its distance to the side.
	ArmUp = 0.5
	// GatherShare: back-foot contact is the last frame before front-foot
	// contact where the feet are still closer than this share of the
	// delivery stride's widest gap (the front leg is still tucked up next
	// to the back leg).
	GatherShare = 0.4
	// Ground: a foot within this height of its height at release is on the
	// ground (front-foot contact is when the front foot gets there).
	Ground = 0.1
)

// bowlingSideOn finds back-foot contact, front-foot contact and release
// in a prepared side-on bowling clip (validated on the fast bowling
// references, docs/learning/05.md):
//
//  1. Release: the delivery stride is the first stride (feet far apart)
//     in which the bowling arm points straight up; release is its frame
//     where the arm points highest. MediaPipe
//     still places a hidden arm, so a hidden bowling arm moves this rule
//     by a few frames, not more (the Andrew Tye reference).
//  2. Front-foot contact: going back from release, the first frame where
//     the front foot (the foot ahead at release) is still on the ground.
//  3. Back-foot contact, measured at the gather: the last frame before
//     front-foot contact where the feet are still together. The back foot
//     is down then, but it may have landed up to about 0.1 s earlier. The
//     touchdown itself is not used: in the broadcast replays the camera
//     zooms and pans, so a foot's height in the picture drifts by more
//     than the lift of a foot (docs/learning/05.md).
func bowlingSideOn(c Clip, minStride float64) (Phases, error) {
	n := len(c.Frames)
	gap := make([]float64, n)
	lift := make([]float64, n)
	for f, fr := range c.Frames {
		gap[f] = math.Abs(fr[LAnkle].X - fr[RAnkle].X)
		// How straight up the bowling arm points: the wrist's height above
		// the bowling shoulder, less its distance to the side. An arm
		// swinging up behind the body in the follow-through scores low.
		lift[f] = (fr[RShoulder].Y - fr[RWrist].Y) - math.Abs(fr[RWrist].X-fr[RShoulder].X)
	}

	// 1. Release. Each run of frames with the feet at least minStride
	// apart is a stride; the run-up, the delivery and the follow-through
	// all have them. The delivery stride is the first one where the
	// bowling arm points straight up (lift of ArmUp or more); the
	// follow-through comes after it, and its arm swings are not straight
	// up. If the arm is never seen straight up (it can be hidden behind
	// the body), the delivery stride is the one with the largest sum of
	// highest lift and widest gap. Release is the stride's frame of
	// highest lift.
	release, widest, ok := deliveryStride(gap, lift, minStride)
	if !ok {
		return nil, noDelivery(fmt.Sprintf("the feet were never more than %.1f torso lengths apart", maxOf(gap)))
	}

	// 2. Front-foot contact: the front foot's height in the picture.
	footY := func(f int) float64 {
		fr := c.Frames[f]
		front := fr[LAnkle]
		if fr[RAnkle].X > front.X {
			front = fr[RAnkle]
		}
		return c.Hip[f].Y + front.Y
	}
	ground := footY(release)
	ffc := release
	for f := release - 1; f >= 0 && footY(f) >= ground-Ground; f-- {
		ffc = f
	}
	return gather(gap, ffc, release, widest)
}

// gather finishes the bowling phases: back-foot contact, measured at the
// gather, is the last frame before front-foot contact where the feet are
// still together. The back foot is down and the front knee is tucked up;
// the stride opens next.
func gather(gap []float64, ffc, release int, widest float64) (Phases, error) {
	bfc := -1
	for f := ffc - 1; f >= 0; f-- {
		if gap[f] < GatherShare*widest {
			bfc = f
			break
		}
	}
	if bfc < 0 || ffc == release {
		return nil, noDelivery("the run-up, the jump and the landing of the front foot are not all in the clip")
	}
	return Phases{BackFootContact: bfc, FrontFootContact: ffc, ReleasePhase: release}, nil
}

func noDelivery(why string) *Rejection {
	return &Rejection{"no_delivery", "The delivery was not found (" + why + "). Film the last few strides, the delivery and the follow-through, side-on, with the whole body in the picture."}
}

// Front-on bowling (camera behind the stumps, the bowler running toward
// it or away). The stride goes along the camera's line of sight, so the
// feet gap is measured in depth (D, from MediaPipe's world z) and the foot
// height in the picture says nothing about the ground (a foot nearer the
// camera is lower in the picture). The rules:
//
//  1. Release, as side-on: the first stride (depth gap at least
//     FrontOnStride) with the bowling arm straight up, at its frame of
//     highest lift; or the stride with the largest lift + gap.
//  2. Front-foot contact: going back from release, the first frame where
//     the stride is still open to FrontOnLanded of its gap at release. The
//     front foot stays planted from landing to release, so the gap holds;
//     before landing the front leg is still reaching out.
//  3. Back-foot contact at the gather, as side-on.
//
// No front-on browser reference exists yet, so these values are a first
// guess, tested on synthetic clips only (docs/learning/06.md).
const (
	FrontOnStride = 1.0
	FrontOnLanded = 0.85
)

func bowlingFrontOn(c Clip) (Phases, error) {
	n := len(c.Frames)
	gap := make([]float64, n)
	lift := make([]float64, n)
	for f, fr := range c.Frames {
		gap[f] = math.Abs(fr[LAnkle].D - fr[RAnkle].D)
		lift[f] = (fr[RShoulder].Y - fr[RWrist].Y) - math.Abs(fr[RWrist].X-fr[RShoulder].X)
	}
	top, wide, ok := deliveryStride(gap, lift, FrontOnStride)
	if !ok {
		return nil, noDelivery(fmt.Sprintf("the feet were never more than %.1f torso lengths apart along the pitch", maxOf(gap)))
	}
	ffc := top
	for f := top - 1; f >= 0 && gap[f] >= FrontOnLanded*gap[top]; f-- {
		ffc = f
	}
	return gather(gap, ffc, top, wide)
}

// deliveryStride is release rule 1: the frame of highest lift in the
// first stride where the bowling arm points straight up, else in the
// stride with the largest highest lift + widest gap. It returns that
// stride's widest gap too.
func deliveryStride(gap, lift []float64, min float64) (top int, wide float64, ok bool) {
	type stride struct {
		top  int
		wide float64
	}
	var strides []stride
	for f := 0; f < len(gap); {
		if gap[f] < min {
			f++
			continue
		}
		st := stride{top: f}
		for ; f < len(gap) && gap[f] >= min; f++ {
			if lift[f] > lift[st.top] {
				st.top = f
			}
			st.wide = max(st.wide, gap[f])
		}
		strides = append(strides, st)
	}
	if len(strides) == 0 {
		return 0, 0, false
	}
	for _, st := range strides {
		if lift[st.top] >= ArmUp {
			return st.top, st.wide, true
		}
	}
	best := strides[0]
	for _, st := range strides[1:] {
		if lift[st.top]+st.wide > lift[best.top]+best.wide {
			best = st
		}
	}
	return best.top, best.wide, true
}

func maxOf(v []float64) float64 {
	m := 0.0
	for _, x := range v {
		m = max(m, x)
	}
	return m
}

// Batting phases (GLOSSARY): stance, stride and contact. PoseForge
// (arXiv 2608.05971) reads its metrics in a "pre-backlift" and a
// "backlift to contact" window but publishes no rule to find them, so
// these rules are ours. Each uses positions inside one frame, in torso
// lengths, like the bowling rules: the feet gap along the line to the
// bowler (X side-on, depth D front-on) and the hands (wrist midpoint).
//
//  1. Stance: the batter's set-up. The stance gap is the median feet gap
//     of the first StanceShare of the clip; the step starts at the first
//     frame where the gap has changed by StepMove (a front-foot stride
//     widens it, a step back and across changes it too). Stance is the
//     frame before.
//  2. Stride: the stepping foot is down at the first frame after the step
//     starts where the change in gap, smoothed over StrideSmooth frames,
//     reaches StrideShare of its largest.
//  3. Contact: from the stride on, the lowest point of the hands' swing
//     (most shots), or their furthest point toward the bowler (pull and
//     hook: a horizontal bat). The search ends once the hands have come
//     back by SwingBack: the follow-through.
//
// No browser reference of a batting shot exists yet: these rules are
// tested on synthetic clips and checked by eye on the old CSV batters
// (docs/learning/06.md).
const (
	StanceShare = 0.15
	StepMove    = 0.3
	StrideShare = 0.8
	SwingBack   = 0.5
	// StrideSmooth is the running median's width in frames (about 0.2 s
	// at 30 fps).
	StrideSmooth = 7
)

// runningMedian is the median of each value and its neighbours, w values
// wide (fewer at the ends).
func runningMedian(v []float64, w int) []float64 {
	out := make([]float64, len(v))
	for i := range v {
		lo, hi := max(0, i-w/2), min(len(v), i+w/2+1)
		out[i] = median(v[lo:hi])
	}
	return out
}

func battingPhases(c Clip, rule contactRule) (Phases, error) {
	n := len(c.Frames)
	gap := make([]float64, n)
	for f, fr := range c.Frames {
		gap[f] = math.Abs(forward(c, fr[LAnkle]) - forward(c, fr[RAnkle]))
	}
	first := max(3, int(StanceShare*float64(n)))
	if first >= n {
		return nil, noShot("the clip is too short")
	}
	base := median(gap[:first])
	step := -1
	for f := 1; f < n; f++ {
		if math.Abs(gap[f]-base) >= StepMove {
			step = f
			break
		}
	}
	if step < 0 {
		return nil, noShot("the feet did not move")
	}
	// The change in gap, smoothed by a running median: a one-frame jump
	// of a tracked ankle must not set the largest change, or the stride
	// lands on it, late in the clip (docs/learning/detection-mixup.md).
	moved := make([]float64, n)
	for f := range moved {
		moved[f] = math.Abs(gap[f] - base)
	}
	smooth := runningMedian(moved, StrideSmooth)
	most := 0.0
	for f := step; f < n; f++ {
		most = max(most, smooth[f])
	}
	stride := step
	for f := step; f < n; f++ {
		if smooth[f] >= StrideShare*most {
			stride = f
			break
		}
	}

	// The hands: the wrist midpoint, when both wrists are seen.
	hand := func(f int) (fw, y float64, ok bool) {
		fr := c.Frames[f]
		if !fr[LWrist].Seen || !fr[RWrist].Seen {
			return 0, 0, false
		}
		return (forward(c, fr[LWrist]) + forward(c, fr[RWrist])) / 2, (fr[LWrist].Y + fr[RWrist].Y) / 2, true
	}
	// along is the value the contact rule looks for the most of: how low
	// the hands are (y grows down), or how far forward.
	along := func(f int) (float64, bool) {
		fw, y, ok := hand(f)
		if rule == handsForward {
			return fw, ok
		}
		return y, ok
	}
	contact, best := -1, math.Inf(-1)
	for f := stride; f < n; f++ {
		v, ok := along(f)
		if !ok {
			continue
		}
		if v > best {
			contact, best = f, v
		} else if v < best-SwingBack {
			break // the follow-through
		}
	}
	if contact < 0 {
		return nil, noShot("the hands were not seen after the stride")
	}
	return Phases{StancePhase: step - 1, StridePhase: stride, ContactPhase: contact}, nil
}

func noShot(why string) *Rejection {
	return &Rejection{"no_shot", "The shot was not found (" + why + "). Film the whole shot, from the stance to the follow-through, with the whole body in the picture."}
}
