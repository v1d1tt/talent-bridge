// Package coach is the coach agent (GLOSSARY: coach agent). It explains a
// scored session's faults and builds a 4-week drill plan.
//
// The server computes every number; the agent only explains and plans. The
// agent loop is Google ADK for Go v2: an llmagent with typed function tools
// (tools.go) run by an ADK runner (coach.go). The agent hands in its answer
// through the submit_coaching tool, and the grounding check (ground.go) runs
// on that answer: every number must equal a tool value, every drill must come
// from the drill catalogue, and the fault order must match the scoring. If
// the model fails, times out or is not grounded, the template fallback
// (fallback.go) writes the note instead.
package coach

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// Directions of a fault: the athlete's value is below (low) or above (high)
// the pros' range.
const (
	Low  = "low"
	High = "high"
)

// FaultType is a metric plus a direction, for example "front_knee.low"
// (GLOSSARY: fault type). Drills are linked to fault types.
func FaultType(f scoring.Fault) string {
	d := High
	if f.Value < f.Lo {
		d = Low
	}
	return f.Metric + "." + d
}

// FaultCode names one fault: its sheet cell, for example
// "release.front_knee" (GLOSSARY: fault code). A sheet has each cell once,
// so a code is unique within a session.
func FaultCode(f scoring.Fault) string { return f.Phase + "." + f.Metric }

// Drill is one exercise of the drill catalogue (GLOSSARY: drill). The
// catalogue lives in the drills table (migration 00008); testdata/drills.json
// is the same list for tests and the eval, and a database test keeps the two
// equal.
type Drill struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Dose        string   `json:"dose"`
	Group       string   `json:"group"` // fast, spin or batting (GroupOf)
	Fixes       []string `json:"fixes"` // fault types
}

// Catalogue is the fixed drill list, in catalogue order.
type Catalogue struct {
	drills []Drill
	byCode map[string]Drill
}

// NewCatalogue checks the drills (unique codes, a known group, known fault
// types) and returns the catalogue.
func NewCatalogue(drills []Drill) (*Catalogue, error) {
	c := &Catalogue{drills: drills, byCode: map[string]Drill{}}
	for _, d := range drills {
		if d.Code == "" || d.Name == "" {
			return nil, fmt.Errorf("coach: drill with no code or name")
		}
		if d.Group != GroupFast && d.Group != GroupSpin && d.Group != GroupBatting {
			return nil, fmt.Errorf("coach: drill %q has unknown group %q", d.Code, d.Group)
		}
		if _, dup := c.byCode[d.Code]; dup {
			return nil, fmt.Errorf("coach: drill %q twice", d.Code)
		}
		for _, t := range d.Fixes {
			if !knownFaultType(t) {
				return nil, fmt.Errorf("coach: drill %q fixes unknown fault type %q", d.Code, t)
			}
		}
		c.byCode[d.Code] = d
	}
	return c, nil
}

// ParseCatalogue reads a JSON list of drills.
func ParseCatalogue(b []byte) (*Catalogue, error) {
	var drills []Drill
	if err := json.Unmarshal(b, &drills); err != nil {
		return nil, err
	}
	return NewCatalogue(drills)
}

// Drills returns the drills in catalogue order.
func (c *Catalogue) Drills() []Drill { return slices.Clone(c.drills) }

// Get returns a drill by code.
func (c *Catalogue) Get(code string) (Drill, bool) {
	d, ok := c.byCode[code]
	return d, ok
}

// For returns the drills of a group that fix a fault type, in catalogue order.
func (c *Catalogue) For(group, faultType string) []Drill {
	var out []Drill
	for _, d := range c.drills {
		if d.Group == group && slices.Contains(d.Fixes, faultType) {
			out = append(out, d)
		}
	}
	return out
}

func knownFaultType(t string) bool {
	m, d, ok := strings.Cut(t, ".")
	return ok && slices.Contains(scoring.MetricNames, m) && (d == Low || d == High)
}
