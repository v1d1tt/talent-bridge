package scoring_test

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/pose"
	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// load reads a stored pose sequence (TBP1) from testdata.
func load(t testing.TB, path string) pose.Sequence {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", path))
	if err != nil {
		t.Fatal(err)
	}
	s, err := pose.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type refEntry struct {
	ID, Player, Handedness, File string
}

// firstBowlers are the first three fast bowling side-on references (slice
// 5). Many tests were written for exactly these three; the exported set
// has grown since.
var firstBowlers = []string{
	"e204d325-98ee-436c-83c5-f0e72c6ad9cc", // Bhuvneshwar Kumar
	"e55e2255-aed1-4929-8eb6-32a0cf1ffccc", // Hardik Pandya
	"c33e4c60-1a43-4818-a254-418168be79e9", // Andrew Tye
}

// refSet reads the first three fast bowling side-on references that
// cmd/export-references copied from the database.
func refSet(t testing.TB) []scoring.Reference {
	t.Helper()
	var out []scoring.Reference
	for _, r := range readSet(t, "fast_bowling-side_on") {
		if slices.Contains(firstBowlers, r.ID) {
			out = append(out, r)
		}
	}
	if len(out) != len(firstBowlers) {
		t.Fatalf("found %d of the first %d bowlers in testdata/refs", len(out), len(firstBowlers))
	}
	return out
}

// readSet reads one exported set: testdata/refs/<shot>-<view>.
func readSet(t testing.TB, name string) []scoring.Reference {
	t.Helper()
	dir := filepath.Join("testdata", "refs", name)
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var entries []refEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		t.Fatal(err)
	}
	refs := make([]scoring.Reference, 0, len(entries))
	for _, e := range entries {
		refs = append(refs, scoring.Reference{
			ID: e.ID, Player: e.Player, Handedness: scoring.Handedness(e.Handedness),
			Seq: load(t, filepath.Join("refs", name, e.File)),
		})
	}
	return refs
}

// refSets reads every exported set. The folder name is <shot>-<view>.
func refSets(t testing.TB) []scoring.Set {
	t.Helper()
	dirs, err := os.ReadDir(filepath.Join("testdata", "refs"))
	if err != nil {
		t.Fatal(err)
	}
	var sets []scoring.Set
	for _, d := range dirs {
		code, view, ok := strings.Cut(d.Name(), "-")
		sh, known := scoring.ShotByCode(code)
		if !d.IsDir() || !ok || !known || (view != string(scoring.SideOn) && view != string(scoring.FrontOn)) {
			t.Fatalf("testdata/refs/%s is not <shot>-<view>", d.Name())
		}
		sets = append(sets, scoring.Set{Shot: sh, View: scoring.View(view), Refs: readSet(t, d.Name())})
	}
	return sets
}

// fbSet is the fast bowling side-on set of the given references.
func fbSet(refs []scoring.Reference) scoring.Set {
	return scoring.Set{Shot: fastBowling, View: scoring.SideOn, Refs: refs}
}

func rejection(t *testing.T, err error) *scoring.Rejection {
	t.Helper()
	var r *scoring.Rejection
	if !errors.As(err, &r) {
		t.Fatalf("error %v is not a *scoring.Rejection", err)
	}
	if r.Message == "" {
		t.Fatal("a rejection needs a plain message")
	}
	return r
}

// The view comes from how wide the shoulders and hips look next to the
// torso. Real clips, both views: the browser references and the athlete
// clips are side-on; the old CSV bowlers are front-on and the old CSV
// batters side-on (tags checked by the owner, ADR 0008).
func TestViewOfRealClips(t *testing.T) {
	tests := []struct {
		file string
		want scoring.View
	}{
		{"refs/fast_bowling-side_on/e204d325-98ee-436c-83c5-f0e72c6ad9cc.tbp", scoring.SideOn},
		{"refs/fast_bowling-side_on/e55e2255-aed1-4929-8eb6-32a0cf1ffccc.tbp", scoring.SideOn},
		{"refs/fast_bowling-side_on/c33e4c60-1a43-4818-a254-418168be79e9.tbp", scoring.SideOn},
		{"athletes/bowling-1.tbp", scoring.SideOn},
		{"athletes/bowling-2.tbp", scoring.SideOn},
		{"view/sachin-tendulkar-side_on.tbp", scoring.SideOn},
		{"view/virat-kohli-side_on.tbp", scoring.SideOn},
		{"view/rohit-sharma-side_on.tbp", scoring.SideOn},
		{"view/ab-de-villiers-side_on.tbp", scoring.SideOn},
		{"view/jasprit-bumrah-front_on.tbp", scoring.FrontOn},
		{"view/dale-steyn-front_on.tbp", scoring.FrontOn},
		{"view/lasith-malinga-front_on.tbp", scoring.FrontOn},
		{"view/mitchell-starc-front_on.tbp", scoring.FrontOn},
		{"view/mohammed-shami-front_on.tbp", scoring.FrontOn},
		{"view/bhuvneshwar-kumar-front_on.tbp", scoring.FrontOn},
		{"view/ravindra-jadeja-front_on.tbp", scoring.FrontOn},
		{"view/rashid-khan-front_on.tbp", scoring.FrontOn},
		// Batting filmed square to the pitch stays side-on; filmed straight
		// down the pitch it is front-on (the down-the-pitch rule), though
		// the body looks narrow in both.
		{"view/babar-azam-square-side_on.tbp", scoring.SideOn},
		{"view/ab-de-villiers-down-the-pitch-1.tbp", scoring.FrontOn},
		{"view/ab-de-villiers-down-the-pitch-2.tbp", scoring.FrontOn},
		{"view/babar-azam-down-the-pitch.tbp", scoring.FrontOn},
	}
	for _, tt := range tests {
		t.Run(filepath.Base(tt.file), func(t *testing.T) {
			c, err := scoring.Prepare(load(t, tt.file), scoring.Right)
			if err != nil {
				t.Fatal(err)
			}
			if c.View != tt.want {
				t.Fatalf("view = %q, want %q", c.View, tt.want)
			}
		})
	}
}

// still builds a 2 s, 30 fps clip of one standing pose, drawn by `pose`.
func still(frame func(lm [][]float64)) pose.Sequence {
	s := pose.Sequence{FPS: 30, Width: 1280, Height: 720}
	for range 60 {
		lm := make([][]float64, pose.Landmarks)
		for i := range lm {
			lm[i] = []float64{0.5, 0.5, 0.9, 0, 0, 0}
		}
		frame(lm)
		s.Frames = append(s.Frames, lm)
	}
	return s
}

// set puts landmark l at pixel (px, py) of the 1280 x 720 picture.
func set(lm [][]float64, l int, px, py float64) {
	lm[l][pose.X], lm[l][pose.Y] = px/1280, py/720
}

// body draws a standing person whose shoulders are `sw` pixels apart and
// hips `hw` pixels apart, with a 100 px torso.
func body(sw, hw float64) func(lm [][]float64) {
	return func(lm [][]float64) {
		set(lm, scoring.LShoulder, 640+sw/2, 300)
		set(lm, scoring.RShoulder, 640-sw/2, 300)
		set(lm, scoring.LHip, 640+hw/2, 400)
		set(lm, scoring.RHip, 640-hw/2, 400)
	}
}

// A camera at about 45 degrees shows shoulders and hips at a width that
// is neither side-on nor front-on. That clip is refused with a reason and
// how to film again.
func TestUnclearViewIsRejected(t *testing.T) {
	_, err := scoring.Prepare(still(body(80, 70)), scoring.Right) // (80+70)/2 / 100 = 0.75
	r := rejection(t, err)
	if r.Reason != "unclear_view" {
		t.Fatalf("reason = %q, want unclear_view", r.Reason)
	}
}

func TestClearWidthsGiveAView(t *testing.T) {
	for _, tt := range []struct {
		sw, hw float64
		want   scoring.View
	}{
		{20, 10, scoring.SideOn},   // 0.15
		{50, 40, scoring.SideOn},   // 0.45
		{120, 80, scoring.FrontOn}, // 1.0
		{200, 120, scoring.FrontOn},
	} {
		c, err := scoring.Prepare(still(body(tt.sw, tt.hw)), scoring.Right)
		if err != nil {
			t.Fatalf("%v x %v: %v", tt.sw, tt.hw, err)
		}
		if c.View != tt.want {
			t.Errorf("%v x %v: view %q, want %q", tt.sw, tt.hw, c.View, tt.want)
		}
	}
}

// Low visibility is handled on purpose: a clip where the shoulders and
// hips are rarely seen cannot give a view or a torso length, so it is
// refused rather than measured from guesses.
func TestTorsoMostlyHiddenIsRejected(t *testing.T) {
	s := still(body(20, 10))
	for f := range s.Frames {
		if f%4 != 0 { // seen in 1 frame of 4
			s.Frames[f][scoring.LHip][pose.Visibility] = 0.2
		}
	}
	r := rejection(t, func() error { _, err := scoring.Prepare(s, scoring.Right); return err }())
	if r.Reason != "body_not_seen" {
		t.Fatalf("reason = %q, want body_not_seen", r.Reason)
	}
}

// Normalising: the hips go to (0, 0), lengths are in torsos, and the
// bowler always runs toward +x. The same run filmed from the other side
// (mirrored picture) gives the same numbers.
func TestNormalisedFrame(t *testing.T) {
	run := func(flip bool) scoring.Clip {
		s := pose.Sequence{FPS: 30, Width: 1280, Height: 720}
		for f := range 60 {
			lm := make([][]float64, pose.Landmarks)
			for i := range lm {
				lm[i] = []float64{0.5, 0.5, 0.9, 0, 0, 0}
			}
			x := 300 + float64(f)*10 // runs right, 10 px per frame
			body(20, 10)(lm)
			for _, l := range []int{scoring.LShoulder, scoring.RShoulder, scoring.LHip, scoring.RHip} {
				lm[l][pose.X] += (x - 640) / 1280
			}
			set(lm, scoring.LAnkle, x+60, 580) // the left foot 0.6 torso ahead, 1.8 below the hips
			if flip {
				for i := range lm {
					lm[i][pose.X] = 1 - lm[i][pose.X]
				}
			}
			s.Frames = append(s.Frames, lm)
		}
		c, err := scoring.Prepare(s, scoring.Right)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, flip := range []bool{false, true} {
		c := run(flip)
		p := c.Frames[10][scoring.LAnkle]
		if math.Abs(p.X-0.6) > 1e-6 || math.Abs(p.Y-1.8) > 1e-6 {
			t.Errorf("flip=%v: left ankle at (%.3f, %.3f), want (0.6, 1.8)", flip, p.X, p.Y)
		}
		if h := c.Frames[10][scoring.LHip].X + c.Frames[10][scoring.RHip].X; math.Abs(h) > 1e-6 {
			t.Errorf("flip=%v: hips not centred (sum x %.3f)", flip, h)
		}
		if c.Hip[20].X <= c.Hip[10].X {
			t.Errorf("flip=%v: the run does not go toward +x (%.2f then %.2f)", flip, c.Hip[10].X, c.Hip[20].X)
		}
	}
}

// A left-armer is mirrored to the right-handed frame: his left arm becomes
// the "right" (bowling) arm, so the same code measures both.
func TestLeftHandedIsMirrored(t *testing.T) {
	s := still(func(lm [][]float64) {
		body(20, 10)(lm)
		set(lm, scoring.LWrist, 640, 150) // left hand high: the bowling hand of a left-armer
		set(lm, scoring.RWrist, 640, 450)
	})
	c, err := scoring.Prepare(s, scoring.Left)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Frames[0][scoring.RWrist].Y; math.Abs(got-(-2.5)) > 1e-6 {
		t.Fatalf("bowling (right) wrist y = %.3f, want -2.5 (the left-armer's high hand)", got)
	}
}

// A camera that pans to follow the bowler keeps the hips in one place in
// the picture, or even moves them backwards. The run direction then comes
// from the body: the nose is ahead of the ears and the toes ahead of the
// heels.
func TestPanningCameraKeepsTheRunDirection(t *testing.T) {
	run := func(flip bool) scoring.Clip {
		s := still(func(lm [][]float64) {
			body(20, 10)(lm)
			set(lm, scoring.Nose, 660, 260)   // nose 20 px ahead of the ears
			set(lm, 7, 640, 262)              // left ear
			set(lm, 8, 640, 262)              // right ear
			set(lm, scoring.LAnkle, 700, 580) // front foot ahead
			set(lm, 29, 690, 590)             // left heel
			set(lm, 31, 720, 592)             // left toe, ahead of the heel
			set(lm, 30, 590, 590)             // right heel
			set(lm, 32, 620, 592)             // right toe
		})
		for f, lm := range s.Frames { // the picture drifts backwards: the camera pans faster than the run
			for i := range lm {
				lm[i][pose.X] -= float64(f) * 2 / 1280
			}
		}
		if flip {
			for _, lm := range s.Frames {
				for i := range lm {
					lm[i][pose.X] = 1 - lm[i][pose.X]
				}
			}
		}
		c, err := scoring.Prepare(s, scoring.Right)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	for _, flip := range []bool{false, true} {
		if x := run(flip).Frames[0][scoring.LAnkle].X; x <= 0 {
			t.Errorf("flip=%v: front ankle x = %.2f, want ahead of the hips (> 0)", flip, x)
		}
	}
}
