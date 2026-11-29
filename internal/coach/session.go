package coach

import (
	"math"
	"strings"
	"unicode"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// Session is what one coach run knows: a scored analysis (session) and the
// athlete's earlier sessions of the same shot. The server builds it from
// the database; the eval reads it from testdata/eval/sessions. The tools
// read only this, so a run cannot see another athlete's data.
type Session struct {
	Shot    string          `json:"shot"` // shot name, for example "Fast bowling"
	Score   int             `json:"score"`
	Faults  []scoring.Fault `json:"faults"` // ranked by the scoring, biggest first
	Sheet   []scoring.Mark  `json:"sheet"`
	Matches []Match         `json:"matches"` // every reference, closest first
	History []Past          `json:"history"` // earlier sessions of this shot, newest first
	// FirstName is written by the athlete (their Google name), so it is
	// untrusted: it is cleaned by SafeFirstName and reaches the model only
	// as data.
	FirstName string `json:"first_name"`
}

// Match is one pro reference and the DTW distance to the athlete.
type Match struct {
	Player string  `json:"player"`
	Cost   float64 `json:"cost"` // degrees per aligned frame
}

// Past is one earlier scored session of the same shot.
type Past struct {
	DaysAgo  int    `json:"days_ago"`
	Score    int    `json:"score"`
	TopFault string `json:"top_fault"` // fault code, or "" with no fault
}

// Display names, the same words as the result sheet (web/src/result/sheet.ts).
var (
	phaseNames = map[string]string{
		scoring.BackFootContact:  "Back-foot contact",
		scoring.FrontFootContact: "Front-foot contact",
		scoring.ReleasePhase:     "Release",
	}
	metricNames = map[string]string{
		scoring.FrontKnee:             "Front knee",
		scoring.BowlingElbow:          "Bowling elbow",
		scoring.TrunkLean:             "Trunk lean",
		scoring.HipShoulderSeparation: "Hip-shoulder separation",
		scoring.StrideLength:          "Stride",
	}
)

// Units of a value, used by the grounding check: a number written with "°"
// must equal a value in degrees, and so on.
const (
	UnitDegrees      = "degrees"
	UnitTorsoLengths = "torso lengths"
)

func unitOf(metric string) string {
	if metric == scoring.StrideLength {
		return UnitTorsoLengths
	}
	return UnitDegrees
}

// round is how a value is written everywhere (the result sheet too): whole
// degrees, torso lengths to one decimal.
func round(metric string, v float64) float64 {
	if metric == scoring.StrideLength {
		return math.Round(v*10) / 10
	}
	return math.Round(v)
}

// round1 rounds to one decimal (DTW distances).
func round1(v float64) float64 { return math.Round(v*10) / 10 }

// SafeFirstName keeps the first word of the athlete's name, letters only
// (plus ' and -), at most 20 of them. Anything else (an instruction, a
// number, markup) is dropped, and an empty result means "no name". Even
// so, the name reaches the model only inside a data block, and the
// grounding check still runs on everything the model writes.
func SafeFirstName(name string) string {
	word, _, _ := strings.Cut(strings.TrimSpace(name), " ")
	var b strings.Builder
	n := 0
	for _, r := range word {
		if !unicode.IsLetter(r) && r != '\'' && r != '-' {
			break
		}
		if n == 20 {
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.Trim(b.String(), "'-")
}
