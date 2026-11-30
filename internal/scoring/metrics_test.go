package scoring_test

import (
	"math"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/pose"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// pose drawn on a 1280 x 720 picture, torso 100 px, running toward +x:
//
//	hips at (600, 400), shoulders 100 px up and leaning 30 degrees forward;
//	front (left) leg: knee straight ahead of the hip, ankle straight below
//	the knee (a 90 degree knee); back (right) ankle 200 px behind the front
//	ankle (stride 2 torsos); bowling (right) arm: elbow 120 degrees.
func drawn(lm [][]float64) {
	lean := 30 * math.Pi / 180
	sx, sy := 600+100*math.Sin(lean), 400-100*math.Cos(lean)
	set(lm, scoring.LShoulder, sx+5, sy)
	set(lm, scoring.RShoulder, sx-5, sy)
	set(lm, scoring.LHip, 603, 400)
	set(lm, scoring.RHip, 597, 400)
	set(lm, scoring.LKnee, 680, 400)
	set(lm, scoring.LAnkle, 680, 480)
	set(lm, scoring.RKnee, 560, 450)
	set(lm, scoring.RAnkle, 480, 480)
	// Elbow 120: upper arm straight up from the shoulder, forearm turned
	// 60 degrees from it.
	ex, ey := sx-5, sy-60
	set(lm, scoring.RElbow, ex, ey)
	set(lm, scoring.RWrist, ex+50*math.Sin(60*math.Pi/180), ey-50*math.Cos(60*math.Pi/180))
	// World (metres, seen from above): hip axis along z, shoulder axis
	// turned 35 degrees from it.
	lm[scoring.LHip][pose.WorldZ], lm[scoring.RHip][pose.WorldZ] = 0.15, -0.15
	a := 35 * math.Pi / 180
	lm[scoring.LShoulder][pose.WorldX], lm[scoring.LShoulder][pose.WorldZ] = 0.2*math.Sin(a), 0.2*math.Cos(a)
	lm[scoring.RShoulder][pose.WorldX], lm[scoring.RShoulder][pose.WorldZ] = -0.2*math.Sin(a), -0.2*math.Cos(a)
	// The run: the hips move a little toward +x over the clip.
}

func drawnClip(t *testing.T, edit func(f int, lm [][]float64)) scoring.Clip {
	t.Helper()
	s := pose.Sequence{FPS: 30, Width: 1280, Height: 720}
	for f := range 30 {
		lm := make([][]float64, pose.Landmarks)
		for i := range lm {
			lm[i] = []float64{0.5, 0.5, 0.9, 0, 0, 0}
		}
		drawn(lm)
		for i := range lm { // move right 1 px per frame, so the run goes toward +x
			lm[i][pose.X] += float64(f) / 1280
		}
		if edit != nil {
			edit(f, lm)
		}
		s.Frames = append(s.Frames, lm)
	}
	c, err := scoring.Prepare(s, scoring.Right)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var bowlPhases = scoring.Phases{scoring.BackFootContact: 5, scoring.FrontFootContact: 10, scoring.ReleasePhase: 20}

func find(ms []scoring.Value, phase, metric string) scoring.Value {
	for _, m := range ms {
		if m.Phase == phase && m.Metric == metric {
			return m
		}
	}
	return scoring.Value{Phase: "missing"}
}

// Definitions after PoseForge (Dash and Narechania, arXiv 2608.05971):
// knee and elbow angles from three joints, trunk inclination against the
// vertical, shoulder rotation against the pelvis, stride length between
// the ankles. The expected values are the geometry of the drawn pose.
func TestMetricDefinitions(t *testing.T) {
	c := drawnClip(t, nil)
	ms := scoring.Measure(c, bowlPhases, scoring.BowlingSideOn)
	tests := []struct {
		phase, metric string
		want, within  float64
	}{
		{scoring.FrontFootContact, scoring.FrontKnee, 90, 0.01},
		{scoring.ReleasePhase, scoring.FrontKnee, 90, 0.01},
		{scoring.FrontFootContact, scoring.BowlingElbow, 120, 0.01},
		{scoring.ReleasePhase, scoring.BowlingElbow, 120, 0.01},
		{scoring.BackFootContact, scoring.TrunkLean, 30, 0.6}, // shoulder points are 5 px off the midline
		{scoring.ReleasePhase, scoring.TrunkLean, 30, 0.6},
		{scoring.BackFootContact, scoring.HipShoulderSeparation, 35, 0.01},
		{scoring.FrontFootContact, scoring.HipShoulderSeparation, 35, 0.01},
		{scoring.FrontFootContact, scoring.StrideLength, 2, 0.01},
	}
	for _, tt := range tests {
		m := find(ms, tt.phase, tt.metric)
		if m.Phase == "missing" {
			t.Errorf("%s at %s: not measured at all", tt.metric, tt.phase)
			continue
		}
		if !m.Seen || math.Abs(m.Value-tt.want) > tt.within {
			t.Errorf("%s at %s = %.3f (seen %v), want %v", tt.metric, tt.phase, m.Value, m.Seen, tt.want)
		}
	}
	if len(ms) != len(scoring.BowlingSideOn) {
		t.Errorf("%d measures, want one per sheet cell (%d)", len(ms), len(scoring.BowlingSideOn))
	}
}

// Leaning back (shoulders behind the hips) is a negative lean.
func TestTrunkLeanSign(t *testing.T) {
	c := drawnClip(t, func(_ int, lm [][]float64) {
		for _, l := range []int{scoring.LShoulder, scoring.RShoulder} {
			lm[l][pose.X] -= 2 * 100 * math.Sin(30*math.Pi/180) / 1280
		}
	})
	m := find(scoring.Measure(c, bowlPhases, scoring.BowlingSideOn), scoring.ReleasePhase, scoring.TrunkLean)
	if math.Abs(m.Value-(-30)) > 0.6 {
		t.Fatalf("lean = %.2f, want -30", m.Value)
	}
}

// A metric whose landmarks are not seen at its phase is "not measured"
// (a struck cell), never a guess.
func TestHiddenJointIsNotMeasured(t *testing.T) {
	c := drawnClip(t, func(f int, lm [][]float64) {
		if f == 20 {
			lm[scoring.RWrist][pose.Visibility] = 0.1
		}
	})
	ms := scoring.Measure(c, bowlPhases, scoring.BowlingSideOn)
	if m := find(ms, scoring.ReleasePhase, scoring.BowlingElbow); m.Seen {
		t.Fatalf("elbow at release measured as %.1f from a hidden wrist", m.Value)
	}
	if m := find(ms, scoring.FrontFootContact, scoring.BowlingElbow); !m.Seen {
		t.Fatal("elbow at front-foot contact should still be measured")
	}
}

// The slice 6 metrics, on a drawn front-on body (rules_test.go): shoulders
// straight above the hips, nose 15 px to the left-hip side of the hip
// midpoint (torso 100 px), the bowling arm straight up at frame 20, the
// front ankle 1.6 torso lengths ahead in depth.
func TestFrontOnMetricDefinitions(t *testing.T) {
	c, err := scoring.Prepare(drawAction(scoring.FrontOn, delivery(1.6)), scoring.Right)
	if err != nil {
		t.Fatal(err)
	}
	cells := []scoring.Cell{
		{Phase: scoring.ReleasePhase, Metric: scoring.SideLean},
		{Phase: scoring.ReleasePhase, Metric: scoring.ArmAngle},
		{Phase: scoring.ReleasePhase, Metric: scoring.HeadPosition},
		{Phase: scoring.ReleasePhase, Metric: scoring.StrideLength},
		{Phase: scoring.BackFootContact, Metric: scoring.StanceWidth},
	}
	ms := scoring.Measure(c, scoring.Phases{scoring.BackFootContact: 11, scoring.ReleasePhase: 20}, cells)
	for _, tt := range []struct {
		phase, metric string
		want          float64
	}{
		{scoring.ReleasePhase, scoring.SideLean, 0},
		{scoring.ReleasePhase, scoring.ArmAngle, 0},
		{scoring.ReleasePhase, scoring.HeadPosition, 0.15},
		{scoring.ReleasePhase, scoring.StrideLength, 1.6}, // in depth
		{scoring.BackFootContact, scoring.StanceWidth, 0.2},
	} {
		m := find(ms, tt.phase, tt.metric)
		if !m.Seen || math.Abs(m.Value-tt.want) > 0.01 {
			t.Errorf("%s at %s = %.3f (seen %v), want %v", tt.metric, tt.phase, m.Value, m.Seen, tt.want)
		}
	}
}

// Side lean and head position are measured toward the body's left side
// (after mirroring), so a camera at either end of the pitch gives the same
// sign: here the shoulders lean 30 px toward the left hip, filmed from the
// front and from behind (the picture mirrored).
func TestSideLeanDoesNotDependOnTheCameraEnd(t *testing.T) {
	lean := func(mirror bool) float64 {
		s := drawAction(scoring.FrontOn, delivery(1.6))
		for _, fr := range s.Frames {
			fr[scoring.LShoulder][pose.X] += 30.0 / 1280
			fr[scoring.RShoulder][pose.X] += 30.0 / 1280
			if mirror {
				for _, lm := range fr {
					lm[pose.X] = 1 - lm[pose.X]
				}
			}
		}
		c, err := scoring.Prepare(s, scoring.Right)
		if err != nil {
			t.Fatal(err)
		}
		return find(scoring.Measure(c, scoring.Phases{scoring.ReleasePhase: 20}, []scoring.Cell{{Phase: scoring.ReleasePhase, Metric: scoring.SideLean}}), scoring.ReleasePhase, scoring.SideLean).Value
	}
	want := math.Atan2(30, 100) * 180 / math.Pi // 16.7 degrees
	if a, b := lean(false), lean(true); math.Abs(a-want) > 0.1 || math.Abs(b-want) > 0.1 {
		t.Fatalf("side lean %.1f (front) and %.1f (behind), want %.1f both", a, b, want)
	}
}

// The batter's front elbow is the left arm (after mirroring): drawn here
// at a right angle.
func TestFrontElbow(t *testing.T) {
	c := drawnClip(t, func(_ int, lm [][]float64) {
		set(lm, scoring.LShoulder, 600, 300)
		set(lm, scoring.LElbow, 650, 300)
		set(lm, scoring.LWrist, 650, 350)
	})
	m := find(scoring.Measure(c, scoring.Phases{scoring.ContactPhase: 10}, []scoring.Cell{{Phase: scoring.ContactPhase, Metric: scoring.FrontElbow}}), scoring.ContactPhase, scoring.FrontElbow)
	if !m.Seen || math.Abs(m.Value-90) > 0.01 {
		t.Fatalf("front elbow = %.2f (seen %v), want 90", m.Value, m.Seen)
	}
}
