// Package scoring scores a fast bowling pose sequence against the pro
// references of the same shot and view (ADR 0002). It runs only on the
// server. The steps, each in its own file:
//
//	prepare.go  normalise the clip and detect the view
//	phases.go   find back-foot contact, front-foot contact and release
//	metrics.go  measure joint angles and distances at each phase
//	score.go    align with DTW, compare with the reference range, score
//
// docs/learning/05.md explains every rule and number.
package scoring

import (
	"fmt"
	"math"
	"slices"

	"github.com/v1d1tt/talent-bridge/internal/pose"
)

// MediaPipe landmark numbers used here.
const (
	Nose      = 0
	LEar      = 7
	REar      = 8
	LShoulder = 11
	RShoulder = 12
	LElbow    = 13
	RElbow    = 14
	LWrist    = 15
	RWrist    = 16
	LHip      = 23
	RHip      = 24
	LKnee     = 25
	RKnee     = 26
	LAnkle    = 27
	RAnkle    = 28
	LHeel     = 29
	RHeel     = 30
	LToe      = 31 // MediaPipe's "foot index"
	RToe      = 32
)

// Handedness is the bowling arm.
type Handedness string

const (
	Right Handedness = "right"
	Left  Handedness = "left"
)

// View is the camera angle of a clip (GLOSSARY).
type View string

const (
	SideOn  View = "side_on"
	FrontOn View = "front_on"
)

// Rejection is a clip the scoring refuses. Reason is a stable code for the
// page; Message is plain English that says how to film again.
type Rejection struct {
	Reason  string
	Message string
}

func (r *Rejection) Error() string { return r.Reason + ": " + r.Message }

// MinSeen is the visibility from which a landmark counts as seen. Below it,
// MediaPipe is guessing.
const MinSeen = 0.5

// The view rule: the mean of shoulder width and hip width, divided by the
// torso length, as seen in the picture (median over the frames). Side-on
// bodies look narrow, front-on bodies wide. The limits come from real clips
// (docs/learning/05.md): side-on clips measured 0.11-0.55, front-on clips
// 1.04-1.71. Between the limits the view is unclear.
const (
	SideOnBelow  = 0.6
	FrontOnAbove = 0.9
)

// Point is one landmark in the normalised frame: hip midpoint at (0, 0),
// one unit = the clip's torso length, x toward the batter (the direction
// of the run), y down. Seen is false for a low-visibility landmark.
type Point struct {
	X, Y float64
	Seen bool
	// WX, WZ are MediaPipe's world x and z (metres, z toward the camera),
	// mirrored like X. They give rotations about the vertical axis.
	WX, WZ float64
}

// Frame is the 33 landmarks of one frame.
type Frame [pose.Landmarks]Point

// Clip is a pose sequence ready for scoring.
type Clip struct {
	View   View
	FPS    float64
	Frames []Frame
	// Hip is the hip midpoint of each frame in the picture, in torso
	// lengths, x toward the batter. Feet positions in the picture are
	// Hip + the foot's Point (used to tell when a foot is on the ground).
	Hip []struct{ X, Y float64 }
	// Torso is the torso length in pixels (median of shoulder midpoint to
	// hip midpoint).
	Torso float64
}

// mirror pairs: left and right landmarks swap for a left-handed bowler.
var mirror = func() [pose.Landmarks]int {
	var m [pose.Landmarks]int
	for i := range m {
		m[i] = i
	}
	// MediaPipe numbers the paired points left, right, left, right ...
	for _, p := range [][2]int{{1, 4}, {2, 5}, {3, 6}, {7, 8}, {9, 10}, {11, 12}, {13, 14}, {15, 16}, {17, 18}, {19, 20}, {21, 22}, {23, 24}, {25, 26}, {27, 28}, {29, 30}, {31, 32}} {
		m[p[0]], m[p[1]] = p[1], p[0]
	}
	return m
}()

// Prepare normalises a pose sequence and detects its view. It refuses a
// clip whose body is rarely seen or whose view is unclear.
func Prepare(s pose.Sequence, hand Handedness) (Clip, error) {
	w, h := float64(s.Width), float64(s.Height)
	px := func(lm []float64) (float64, float64) { return lm[pose.X] * w, lm[pose.Y] * h }
	seen := func(fr [][]float64, ls ...int) bool {
		for _, l := range ls {
			if fr[l][pose.Visibility] < MinSeen {
				return false
			}
		}
		return true
	}

	// Torso length and view, from the frames where shoulders and hips are seen.
	var torso, width []float64
	firstSeen, lastSeen := -1, -1
	for f, fr := range s.Frames {
		if !seen(fr, LShoulder, RShoulder, LHip, RHip) {
			continue
		}
		if firstSeen < 0 {
			firstSeen = f
		}
		lastSeen = f
		lsx, lsy := px(fr[LShoulder])
		rsx, rsy := px(fr[RShoulder])
		lhx, lhy := px(fr[LHip])
		rhx, rhy := px(fr[RHip])
		t := math.Hypot((lsx+rsx-lhx-rhx)/2, (lsy+rsy-lhy-rhy)/2)
		if t == 0 {
			continue
		}
		torso = append(torso, t)
		width = append(width, (math.Abs(lsx-rsx)+math.Abs(lhx-rhx))/2/t)
	}
	n := len(s.Frames)
	if len(torso) < 10 || len(torso)*5 < n*2 { // seen in under 40% of the frames
		return Clip{}, &Rejection{"body_not_seen", fmt.Sprintf(
			"The shoulders and hips were seen in only %d of %d frames. Film the whole body, head to feet, in good light, with nothing in front of the bowler.", len(torso), n)}
	}
	T := median(torso)
	ratio := median(width)
	var view View
	switch {
	case ratio < SideOnBelow:
		view = SideOn
	case ratio > FrontOnAbove:
		view = FrontOn
	default:
		return Clip{}, &Rejection{"unclear_view", fmt.Sprintf(
			"The camera angle is not clear (the body looks %.2f torsos wide; side-on is under %.1f, front-on over %.1f). Film again from straight side-on (camera level with the crease, at right angles to the pitch) or from straight front-on (behind the stumps).",
			ratio, SideOnBelow, FrontOnAbove)}
	}

	dir := runDirection(s, firstSeen, lastSeen)

	c := Clip{View: view, FPS: s.FPS, Torso: T, Frames: make([]Frame, n), Hip: make([]struct{ X, Y float64 }, n)}
	last := firstSeen // frames with no person hold the last frame with one (all landmarks unseen)
	for f, fr := range s.Frames {
		src, held := f, false
		if !seen(fr, LHip, RHip) {
			src, held = last, true
		} else {
			last = f
		}
		fr = s.Frames[src]
		lhx, lhy := px(fr[LHip])
		rhx, rhy := px(fr[RHip])
		hx, hy := (lhx+rhx)/2, (lhy+rhy)/2
		c.Hip[f].X, c.Hip[f].Y = dir*hx/T, hy/T
		for l := range pose.Landmarks {
			dst := l
			if hand == Left {
				dst = mirror[l]
			}
			x, y := px(fr[l])
			c.Frames[f][dst] = Point{
				X:    dir * (x - hx) / T,
				Y:    (y - hy) / T,
				Seen: !held && fr[l][pose.Visibility] >= MinSeen,
				WX:   dir * fr[l][pose.WorldX],
				WZ:   fr[l][pose.WorldZ],
			}
		}
	}
	return c, nil
}

// runDirection is +1 when the bowler runs toward +x in the picture, -1
// otherwise. The body says it: in a side-on view the nose is ahead of the
// ears and the toes are ahead of the heels. The vote is the median over
// the frames where those points are seen, so a panning camera (which moves
// the whole body across the picture) does not change it. Only when the
// body gives no vote does the hip movement decide.
func runDirection(s pose.Sequence, firstSeen, lastSeen int) float64 {
	var votes []float64
	seen := func(fr [][]float64, ls ...int) bool {
		for _, l := range ls {
			if fr[l][pose.Visibility] < MinSeen {
				return false
			}
		}
		return true
	}
	for _, fr := range s.Frames {
		v, n := 0.0, 0
		if seen(fr, Nose, LEar, REar) {
			v += fr[Nose][pose.X] - (fr[LEar][pose.X]+fr[REar][pose.X])/2
			n++
		}
		if seen(fr, LHeel, RHeel, LToe, RToe) {
			v += (fr[LToe][pose.X] + fr[RToe][pose.X] - fr[LHeel][pose.X] - fr[RHeel][pose.X]) / 2
			n++
		}
		if n > 0 && v != 0 {
			votes = append(votes, v)
		}
	}
	if len(votes) > 0 {
		if median(votes) < 0 {
			return -1
		}
		return 1
	}
	if s.Frames[lastSeen][LHip][pose.X]+s.Frames[lastSeen][RHip][pose.X] < s.Frames[firstSeen][LHip][pose.X]+s.Frames[firstSeen][RHip][pose.X] {
		return -1
	}
	return 1
}

func median(v []float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}
