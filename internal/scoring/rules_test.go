package scoring_test

import (
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/pose"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// Synthetic clips for the shots that have no browser references yet
// (docs/learning/06.md). Each is drawn frame by frame from a few numbers
// per frame, so the expected phase frames can be worked out by hand.
//
// A drawn body: torso 100 px, hips at (600, 400) in a 1280 x 720 picture,
// facing +x (nose ahead of the ears), y down.

// move is one frame of a drawn action, in torso lengths (100 px).
type move struct {
	gap    float64 // feet gap along the line of the run (side-on: x; front-on: depth)
	handX  float64 // the wrists, ahead of the hips (side-on only)
	handY  float64 // the wrists, below the hips (negative: above)
	lift   float64 // the front foot is off the ground by this much
	armUp  bool    // the right arm points straight up (bowling)
	hidden bool    // the wrists are not seen
}

// drawAction draws one frame per move. Side-on, the body is narrow and the
// stride shows in x; front-on, the body is wide, faces the camera and the
// stride shows in world z (depth), with a world torso of 0.5 m.
func drawAction(view scoring.View, moves []move) pose.Sequence {
	s := pose.Sequence{FPS: 30, Width: 1280, Height: 720}
	half := 5.0 // half the shoulder and hip width, px
	if view == scoring.FrontOn {
		half = 50
	}
	for _, m := range moves {
		lm := make([][]float64, pose.Landmarks)
		for i := range lm {
			lm[i] = []float64{600.0 / 1280, 400.0 / 720, 0.9, 0, 0, 0}
		}
		set(lm, scoring.LHip, 600+half, 400)
		set(lm, scoring.RHip, 600-half, 400)
		set(lm, scoring.LShoulder, 600+half, 300)
		set(lm, scoring.RShoulder, 600-half, 300)
		lm[scoring.LShoulder][pose.WorldY], lm[scoring.RShoulder][pose.WorldY] = -0.5, -0.5
		set(lm, scoring.Nose, 615, 275)
		set(lm, scoring.LEar, 600, 280)
		set(lm, scoring.REar, 600, 280)
		lm[scoring.Nose][pose.WorldZ] = -0.1 // nearer the camera than the ears: facing it

		// Legs: back ankle under the hips; the front ankle `gap` ahead.
		set(lm, scoring.RKnee, 600-half, 480)
		set(lm, scoring.RAnkle, 600-half, 560)
		set(lm, scoring.LKnee, 600+half, 480)
		set(lm, scoring.LAnkle, 600+half, 560)
		if view == scoring.FrontOn {
			lm[scoring.LAnkle][pose.WorldZ] = -m.gap / 2 // 0.5 m per torso, toward the camera
			lm[scoring.LKnee][pose.WorldZ] = -m.gap / 4
		} else {
			set(lm, scoring.LKnee, 600+half+50*m.gap, 480)
			set(lm, scoring.LAnkle, 600+half+100*m.gap, 560-100*m.lift)
		}

		// Arms: both wrists at the hands; elbows half way.
		wx, wy := 600+100*m.handX, 400+100*m.handY
		for _, a := range [][3]int{{scoring.LShoulder, scoring.LElbow, scoring.LWrist}, {scoring.RShoulder, scoring.RElbow, scoring.RWrist}} {
			sx, sy := lm[a[0]][pose.X]*1280, lm[a[0]][pose.Y]*720
			set(lm, a[1], (sx+wx)/2+10, (sy+wy)/2)
			set(lm, a[2], wx, wy)
		}
		if m.armUp {
			set(lm, scoring.RElbow, 600-half, 230)
			set(lm, scoring.RWrist, 600-half, 160)
		}
		if m.hidden {
			lm[scoring.LWrist][pose.Visibility], lm[scoring.RWrist][pose.Visibility] = 0.1, 0.1
		}
		s.Frames = append(s.Frames, lm)
	}
	return s
}

// ramp fills moves[from..to] with gap going linearly from a to b.
func ramp(moves []move, from, to int, a, b float64) {
	for f := from; f <= to; f++ {
		moves[f].gap = a + (b-a)*float64(f-from)/float64(to-from)
	}
}

// drive is 40 frames of a front-foot shot: stance (feet 0.5 apart) to
// frame 12, the stride opens to 1.5 by frame 16 and holds; the hands go
// up to a backlift at frame 14, down to the bottom of the swing at frame
// 20 (1.2 below the hips), then up into the follow-through. Forward, they
// pass the hips at the bottom and reach furthest forward at frame 24.
func drive() []move {
	m := make([]move, 40)
	for f := range m {
		m[f].gap = 0.5
		switch {
		case f <= 8:
			m[f].handY = 0.5
		case f <= 14:
			m[f].handY = 0.5 - 2.0*float64(f-8)/6 // up to -1.5
		case f <= 20:
			m[f].handY = -1.5 + 2.7*float64(f-14)/6 // down to 1.2
		default:
			m[f].handY = 1.2 - 0.32*float64(f-20) // the follow-through
		}
		switch {
		case f <= 14:
			m[f].handX = -0.5
		case f <= 24:
			m[f].handX = -0.5 + 1.5*float64(f-14)/10 // forward to 1.0
		default:
			m[f].handX = 1.0 - 0.2*float64(f-24) // and around
		}
	}
	ramp(m, 12, 16, 0.5, 1.5)
	for f := 17; f < 40; f++ {
		m[f].gap = 1.5
	}
	return m
}

func TestBattingPhases(t *testing.T) {
	still := make([]move, 40)
	for f := range still {
		still[f] = move{gap: 0.5, handY: 0.5}
	}
	hiddenAfterStride := drive()
	for f := 16; f < 40; f++ {
		hiddenAfterStride[f].hidden = true
	}
	tests := []struct {
		name   string
		shot   string
		view   scoring.View
		moves  []move
		want   scoring.Phases
		reason string
	}{
		// The step starts at frame 14 (gap 1.0, 0.5 from the stance gap of
		// 0.5): stance is frame 13. The gap reaches 0.9 of its largest change
		// (1.4) at frame 16: the stride. The hands are lowest at frame 20.
		{"cover drive, side-on", "cover_drive", scoring.SideOn, drive(), scoring.Phases{"stance": 13, "stride": 16, "contact": 20}, ""},
		{"straight drive, front-on (stride in depth)", "straight_drive", scoring.FrontOn, drive(), scoring.Phases{"stance": 13, "stride": 16, "contact": 20}, ""},
		// A pull meets the ball in front of the body, at the hands' most
		// forward point: frame 24 (the follow-through starts after it).
		{"pull, side-on", "pull", scoring.SideOn, drive(), scoring.Phases{"stance": 13, "stride": 16, "contact": 24}, ""},
		{"no step", "forward_defence", scoring.SideOn, still, nil, "no_shot"},
		{"hands hidden after the stride", "cut", scoring.SideOn, hiddenAfterStride, nil, "no_shot"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shot, _ := scoring.ShotByCode(tt.shot)
			c, err := scoring.Prepare(drawAction(tt.view, tt.moves), scoring.Right)
			if err != nil {
				t.Fatal(err)
			}
			if c.View != tt.view {
				t.Fatalf("view %q, want %q", c.View, tt.view)
			}
			p, err := shot.FindPhases(c)
			if tt.reason != "" {
				if r := rejection(t, err); r.Reason != tt.reason {
					t.Fatalf("reason %q, want %q", r.Reason, tt.reason)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, ph := range scoring.BattingPhases {
				if p[ph] != tt.want[ph] {
					t.Errorf("%s at frame %d, want %d (all: %v)", ph, p[ph], tt.want[ph], p)
				}
			}
		})
	}
}

// delivery is 36 frames of a bowling action: run-up strides of 1.0 to
// frame 9, the gather (feet 0.2 apart) at frames 10-12, the delivery
// stride opening to `stride` by frame 16 and holding to frame 24, with
// the bowling arm straight up at frame 20; then the feet come together.
func delivery(stride float64) []move {
	m := make([]move, 36)
	for f := range m {
		m[f].handY = 0.3
		if f < 10 {
			m[f].gap = []float64{0.2, 0.6, 1.0, 0.6}[f%4]
		}
	}
	for f := 10; f <= 12; f++ {
		m[f].gap = 0.2
	}
	ramp(m, 12, 16, 0.2, stride)
	for f := 17; f <= 24; f++ {
		m[f].gap = stride
	}
	ramp(m, 24, 30, stride, 0.3)
	for f := 13; f <= 15; f++ {
		m[f].lift = 0.4 // the front leg reaching out, off the ground
	}
	m[20].armUp = true
	return m
}

func TestBowlingPhases(t *testing.T) {
	tests := []struct {
		name   string
		shot   string
		view   scoring.View
		moves  []move
		want   scoring.Phases
		reason string
	}{
		// Front-on: release at the arm's top (20). Going back, the stride is
		// still open to 0.85 x 1.6 = 1.36 down to frame 16 (frame 15: 1.25):
		// front-foot contact. Before it, the last frame with the feet under
		// 0.4 x 1.6 = 0.64 apart is frame 13 (0.55): back-foot contact.
		{"fast bowling, front-on", "fast_bowling", scoring.FrontOn, delivery(1.6), scoring.Phases{"back_foot_contact": 13, "front_foot_contact": 16, "release": 20}, ""},
		// A spinner's 1.3 stride: a stride for a spinner (1.2 and over), not
		// for a fast bowler (1.5). Side-on, front-foot contact is the first
		// frame back from release with the front foot down: it is lifted at
		// frames 13-15, so 16. Side-on the drawn ankles sit 0.1 apart even
		// at a gap of 0 (the hip width), so the widest gap is 1.4. Back-foot
		// contact: the last frame before 16 with the feet under 0.4 x 1.4 =
		// 0.56 apart: frame 12 (0.3; frame 13 is 0.575).
		{"off spin, side-on, 1.3 stride", "off_spin", scoring.SideOn, delivery(1.3), scoring.Phases{"back_foot_contact": 12, "front_foot_contact": 16, "release": 20}, ""},
		{"fast bowling, side-on, 1.3 stride", "fast_bowling", scoring.SideOn, delivery(1.3), nil, "no_delivery"},
		{"leg spin, front-on, no stride", "leg_spin", scoring.FrontOn, delivery(0.5), nil, "no_delivery"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shot, _ := scoring.ShotByCode(tt.shot)
			c, err := scoring.Prepare(drawAction(tt.view, tt.moves), scoring.Right)
			if err != nil {
				t.Fatal(err)
			}
			p, err := shot.FindPhases(c)
			if tt.reason != "" {
				if r := rejection(t, err); r.Reason != tt.reason {
					t.Fatalf("reason %q, want %q (phases %v)", r.Reason, tt.reason, p)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, ph := range scoring.BowlingPhases {
				if p[ph] != tt.want[ph] {
					t.Errorf("%s at frame %d, want %d (all: %v)", ph, p[ph], tt.want[ph], p)
				}
			}
		})
	}
}
