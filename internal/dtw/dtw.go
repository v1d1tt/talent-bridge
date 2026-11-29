// Package dtw is dynamic time warping, written by hand (ADR 0002).
//
// DTW lines up two sequences that show the same movement at different
// speeds. It finds the cheapest monotone path through the table of all
// (i, j) frame pairs, from (0, 0) to (n-1, m-1), where each step moves to
// (i+1, j), (i, j+1) or (i+1, j+1). The table is filled row by row with
// dynamic programming:
//
//	D[i][j] = cost(i, j) + min(D[i-1][j], D[i][j-1], D[i-1][j-1])
//
// A Sakoe-Chiba band keeps the path near the scaled diagonal: row i may only
// use columns within `radius` of i*(m-1)/(n-1). That cuts the work from
// O(n*m) to O(n*radius) and stops absurd alignments (the whole of one clip
// matched to a single frame of the other). docs/learning/05.md has the
// worked example and the benchmark.
package dtw

import (
	"errors"
	"math"
)

// Result is the cheapest alignment.
type Result struct {
	// Cost is the mean step cost along the path: the total cost divided by
	// the number of steps. Dividing by the path length makes long and short
	// clips comparable.
	Cost float64
	// Path holds the aligned (i, j) frame pairs, from (0, 0) to (n-1, m-1).
	Path [][2]int
}

// Distance aligns a (n frames) with b (m frames). Every frame holds the same
// number of features. The cost of one pair of frames is the mean absolute
// difference over the features that both frames have (a NaN feature, "not
// measured", is left out; a pair with no common feature costs 0). radius is
// the band half-width in frames of b.
func Distance(a, b [][]float64, radius int) (Result, error) {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return Result{}, errors.New("dtw: empty sequence")
	}
	if radius < 0 {
		return Result{}, errors.New("dtw: negative radius")
	}
	k := len(a[0])
	for _, s := range [][][]float64{a, b} {
		for _, f := range s {
			if len(f) != k {
				return Result{}, errors.New("dtw: frames have different feature counts")
			}
		}
	}

	lo, hi := band(n, m, radius)
	// D is stored row by row, only inside the band: row i holds columns
	// lo[i]..hi[i]. Cells outside the band are +Inf.
	inf := math.Inf(1)
	rows := make([][]float64, n)
	at := func(i, j int) float64 {
		if i < 0 || j < 0 || j < lo[i] || j > hi[i] {
			return inf
		}
		return rows[i][j-lo[i]]
	}
	for i := range n {
		rows[i] = make([]float64, hi[i]-lo[i]+1)
		for j := lo[i]; j <= hi[i]; j++ {
			c := cost(a[i], b[j])
			if i == 0 && j == 0 {
				rows[i][0] = c
				continue
			}
			rows[i][j-lo[i]] = c + min(at(i-1, j), at(i, j-1), at(i-1, j-1))
		}
	}

	// Walk back from the last cell along the cheapest predecessors.
	path := [][2]int{{n - 1, m - 1}}
	for i, j := n-1, m-1; i > 0 || j > 0; {
		up, left, diag := at(i-1, j), at(i, j-1), at(i-1, j-1)
		switch {
		case diag <= up && diag <= left:
			i, j = i-1, j-1
		case up <= left:
			i--
		default:
			j--
		}
		path = append(path, [2]int{i, j})
	}
	for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
		path[l], path[r] = path[r], path[l]
	}
	return Result{Cost: at(n-1, m-1) / float64(len(path)), Path: path}, nil
}

// band returns, for each row i, the first and last column inside the
// Sakoe-Chiba band around the scaled diagonal j = i*(m-1)/(n-1). A row's
// range is widened where needed so it still touches the row before (when b
// is much longer than a, a thin band would otherwise leave gaps and no path).
func band(n, m, radius int) (lo, hi []int) {
	lo, hi = make([]int, n), make([]int, n)
	slope := 0.0
	if n > 1 {
		slope = float64(m-1) / float64(n-1)
	}
	for i := range n {
		c := float64(i) * slope
		lo[i] = max(0, int(math.Floor(c-float64(radius)+1e-9)))
		hi[i] = min(m-1, int(math.Ceil(c+float64(radius)-1e-9)))
		if i > 0 && lo[i] > hi[i-1]+1 {
			lo[i] = hi[i-1] + 1
		}
		hi[i] = max(hi[i], lo[i])
	}
	hi[n-1] = m - 1
	return lo, hi
}

func cost(x, y []float64) float64 {
	sum, used := 0.0, 0
	for k := range x {
		if math.IsNaN(x[k]) || math.IsNaN(y[k]) {
			continue
		}
		sum += math.Abs(x[k] - y[k])
		used++
	}
	if used == 0 {
		return 0
	}
	return sum / float64(used)
}
