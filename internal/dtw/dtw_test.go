package dtw_test

import (
	"math"
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/dtw"
)

// seq builds a one-feature sequence from plain numbers.
func seq(v ...float64) [][]float64 {
	out := make([][]float64, len(v))
	for i, x := range v {
		out[i] = []float64{x}
	}
	return out
}

// ramp is 0, 10, 20, ... with n steps: a movement with no pauses.
func ramp(n int) []float64 {
	v := make([]float64, n)
	for i := range v {
		v[i] = float64(i * 10)
	}
	return v
}

// slow plays v at half speed: every value twice.
func slow(v []float64) []float64 {
	out := make([]float64, 0, 2*len(v))
	for _, x := range v {
		out = append(out, x, x)
	}
	return out
}

func add(v []float64, c float64) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = x + c
	}
	return out
}

// Known pairs. The expected costs come from the definition (mean absolute
// difference per step of the cheapest alignment), worked out by hand.
func TestDistance(t *testing.T) {
	tests := []struct {
		name   string
		a, b   [][]float64
		radius int
		want   float64
	}{
		{"identical", seq(ramp(20)...), seq(ramp(20)...), 2, 0},
		{"same movement at half speed", seq(ramp(20)...), seq(slow(ramp(20))...), 2, 0},
		{"time-stretched, other order", seq(slow(ramp(20))...), seq(ramp(20)...), 2, 0},
		{"every value 5 higher", seq(ramp(20)...), seq(add(ramp(20), 5)...), 2, 5},
		// A one-step delay: b starts with an extra 0. DTW maps both
		// leading zeros of b to a's first value, so nothing is lost.
		{"shifted by one frame", seq(0, 10, 20, 30, 40), seq(0, 0, 10, 20, 30, 40), 1, 0},
		// The same delay of 3 frames needs a band of at least 3 around the
		// scaled diagonal. With radius 0 the path must follow the diagonal:
		// steps cost 0, 10, 20, 20, 10, 0, so 60 / 6 = 10.
		{"shift wider than the band", seq(0, 0, 0, 0, 10, 20), seq(0, 10, 20, 20, 20, 20), 0, 10},
		{"shift inside the band", seq(0, 0, 0, 0, 10, 20), seq(0, 10, 20, 20, 20, 20), 3, 0},
		// Two features: the cost of a step is the mean over the features.
		{"two features", [][]float64{{0, 0}, {10, 10}}, [][]float64{{2, 4}, {12, 14}}, 1, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := dtw.Distance(tt.a, tt.b, tt.radius)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(got.Cost-tt.want) > 1e-9 {
				t.Fatalf("cost = %v, want %v (path %v)", got.Cost, tt.want, got.Path)
			}
		})
	}
}

// A missing value (NaN: not measured in that frame) is left out of the
// step cost instead of making the whole distance NaN.
func TestDistanceSkipsMissingFeatures(t *testing.T) {
	nan := math.NaN()
	a := [][]float64{{0, nan}, {10, 10}}
	b := [][]float64{{0, 50}, {10, 12}}
	got, err := dtw.Distance(a, b, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := 1.0 / 2; math.Abs(got.Cost-want) > 1e-9 { // step costs 0 and 2/2, over 2 steps
		t.Fatalf("cost = %v, want %v", got.Cost, want)
	}
}

func TestPathRunsCornerToCornerInSteps(t *testing.T) {
	a, b := seq(ramp(7)...), seq(slow(ramp(7))...)
	got, err := dtw.Distance(a, b, 2)
	if err != nil {
		t.Fatal(err)
	}
	p := got.Path
	if p[0] != [2]int{0, 0} || p[len(p)-1] != [2]int{len(a) - 1, len(b) - 1} {
		t.Fatalf("path %v does not join (0,0) to the last pair", p)
	}
	for k := 1; k < len(p); k++ {
		di, dj := p[k][0]-p[k-1][0], p[k][1]-p[k-1][1]
		if di < 0 || dj < 0 || di > 1 || dj > 1 || di+dj == 0 {
			t.Fatalf("step %v -> %v is not a single DTW step", p[k-1], p[k])
		}
	}
	// Each frame of a lines up with the two copies of itself in b.
	for _, ij := range p {
		if a[ij[0]][0] != b[ij[1]][0] {
			t.Fatalf("pair %v joins %v and %v", ij, a[ij[0]][0], b[ij[1]][0])
		}
	}
}

func TestDistanceRefusesBadInput(t *testing.T) {
	for name, c := range map[string][2][][]float64{
		"empty":          {nil, seq(1)},
		"feature counts": {{{1, 2}}, {{1}}},
		"ragged frames":  {{{1}, {1, 2}}, {{1}, {1}}},
	} {
		if _, err := dtw.Distance(c[0], c[1], 1); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := dtw.Distance(seq(1, 2), seq(1, 2), -1); err == nil {
		t.Error("negative radius: no error")
	}
}

// 300 x 300 frames is a 10 s clip at 30 fps against a reference of the
// same length; 8 features as in scoring.
func benchSeq(n int, phase float64) [][]float64 {
	out := make([][]float64, n)
	for i := range out {
		f := make([]float64, 8)
		for k := range f {
			f[k] = 90 + 60*math.Sin(float64(i)/20+phase+float64(k))
		}
		out[i] = f
	}
	return out
}

func BenchmarkDistance(b *testing.B) {
	x, y := benchSeq(300, 0), benchSeq(300, 0.3)
	for _, r := range []int{30, 300} { // a 10% band, and no band (full table)
		b.Run(map[int]string{30: "band-10pct", 300: "full"}[r], func(b *testing.B) {
			for b.Loop() {
				if _, err := dtw.Distance(x, y, r); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
