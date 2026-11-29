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
	ms := scoring.Measure(c, scoring.Phases{BackFootContact: 5, FrontFootContact: 10, Release: 20})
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
	if len(ms) != len(scoring.Cells) {
		t.Errorf("%d measures, want one per sheet cell (%d)", len(ms), len(scoring.Cells))
	}
}

// Leaning back (shoulders behind the hips) is a negative lean.
func TestTrunkLeanSign(t *testing.T) {
	c := drawnClip(t, func(_ int, lm [][]float64) {
		for _, l := range []int{scoring.LShoulder, scoring.RShoulder} {
			lm[l][pose.X] -= 2 * 100 * math.Sin(30*math.Pi/180) / 1280
		}
	})
	m := find(scoring.Measure(c, scoring.Phases{BackFootContact: 5, FrontFootContact: 10, Release: 20}), scoring.ReleasePhase, scoring.TrunkLean)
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
	ms := scoring.Measure(c, scoring.Phases{BackFootContact: 5, FrontFootContact: 10, Release: 20})
	if m := find(ms, scoring.ReleasePhase, scoring.BowlingElbow); m.Seen {
		t.Fatalf("elbow at release measured as %.1f from a hidden wrist", m.Value)
	}
	if m := find(ms, scoring.FrontFootContact, scoring.BowlingElbow); !m.Seen {
		t.Fatal("elbow at front-foot contact should still be measured")
	}
}
