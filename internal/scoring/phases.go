package scoring

import (
	"fmt"
	"math"
)

// Phase names (GLOSSARY): the key moments of a fast bowling delivery.
const (
	BackFootContact  = "back_foot_contact"
	FrontFootContact = "front_foot_contact"
	ReleasePhase     = "release"
)

// PhaseNames in time order.
var PhaseNames = []string{BackFootContact, FrontFootContact, ReleasePhase}

// Phases holds the frame of each key moment.
type Phases struct {
	BackFootContact  int `json:"back_foot_contact"`
	FrontFootContact int `json:"front_foot_contact"`
	Release          int `json:"release"`
}

// Frame returns the frame of a phase by name.
func (p Phases) Frame(name string) int {
	switch name {
	case BackFootContact:
		return p.BackFootContact
	case FrontFootContact:
		return p.FrontFootContact
	default:
		return p.Release
	}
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

// FindPhases finds back-foot contact, front-foot contact and release in a
// prepared fast bowling clip:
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
func FindPhases(c Clip) (Phases, error) {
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

	// 1. Release. Each run of frames with the feet at least MinStride
	// apart is a stride; the run-up, the delivery and the follow-through
	// all have them. The delivery stride is the first one where the
	// bowling arm points straight up (lift of ArmUp or more); the
	// follow-through comes after it, and its arm swings are not straight
	// up. If the arm is never seen straight up (it can be hidden behind
	// the body), the delivery stride is the one with the largest sum of
	// highest lift and widest gap. Release is the stride's frame of
	// highest lift.
	type stride struct {
		top  int     // frame of the highest lift
		wide float64 // widest gap
	}
	var strides []stride
	for f := 0; f < n; {
		if gap[f] < MinStride {
			f++
			continue
		}
		st := stride{top: f}
		for ; f < n && gap[f] >= MinStride; f++ {
			if lift[f] > lift[st.top] {
				st.top = f
			}
			st.wide = max(st.wide, gap[f])
		}
		strides = append(strides, st)
	}
	if len(strides) == 0 {
		far := 0.0
		for _, g := range gap {
			far = max(far, g)
		}
		return Phases{}, noDelivery(fmt.Sprintf("the feet were never more than %.1f torso lengths apart", far))
	}
	pick := -1
	for i, st := range strides {
		if lift[st.top] >= ArmUp {
			pick = i
			break
		}
	}
	if pick < 0 {
		pick = 0
		for i, st := range strides {
			if lift[st.top]+st.wide > lift[strides[pick].top]+strides[pick].wide {
				pick = i
			}
		}
	}
	var p Phases
	p.Release = strides[pick].top
	widest := strides[pick].wide

	// 2. Front-foot contact: the front foot's height in the picture.
	footY := func(f int) float64 {
		fr := c.Frames[f]
		front := fr[LAnkle]
		if fr[RAnkle].X > front.X {
			front = fr[RAnkle]
		}
		return c.Hip[f].Y + front.Y
	}
	ground := footY(p.Release)
	p.FrontFootContact = p.Release
	for f := p.Release - 1; f >= 0 && footY(f) >= ground-Ground; f-- {
		p.FrontFootContact = f
	}

	// 3. Back-foot contact, measured at the gather: the last frame before
	// front-foot contact where the feet are still together. The back foot
	// is down and the front knee is tucked up; the stride opens next.
	p.BackFootContact = -1
	for f := p.FrontFootContact - 1; f >= 0; f-- {
		if gap[f] < GatherShare*widest {
			p.BackFootContact = f
			break
		}
	}
	if p.BackFootContact < 0 || p.FrontFootContact == p.Release {
		return Phases{}, noDelivery("the run-up, the jump and the landing of the front foot are not all in the clip")
	}
	return p, nil
}

func noDelivery(why string) *Rejection {
	return &Rejection{"no_delivery", "The delivery was not found (" + why + "). Film the last few strides, the delivery and the follow-through, side-on, with the whole body in the picture."}
}
