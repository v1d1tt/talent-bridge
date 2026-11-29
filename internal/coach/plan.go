package coach

import (
	"fmt"
	"slices"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// Weeks is the length of a drill plan.
const Weeks = 4

// MaxFocus is how many faults one plan works on.
const MaxFocus = 3

// PlanDrill is one drill written into a week of the practice log.
type PlanDrill struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Dose        string `json:"dose"`
	For         string `json:"for,omitempty"` // the fault code it works on; empty for the general drill
}

// Week is one column of the practice log.
type Week struct {
	Week   int         `json:"week"`
	Focus  []string    `json:"focus"` // fault codes worked on this week
	Drills []PlanDrill `json:"drills"`
}

// Plan is a 4-week drill plan (GLOSSARY: drill plan).
type Plan struct {
	Focus []string `json:"focus"` // fault codes, most important first
	Weeks []Week   `json:"weeks"`
}

// BuildPlan builds the 4-week plan for the chosen faults, only from the
// catalogue. It is plain code, not the model: the agent picks the faults,
// the server writes the plan.
//
//	week 1: fault 1
//	week 2: fault 1 + fault 2
//	week 3: fault 2 + fault 3
//	week 4: every fault, one drill each
//
// Each fault's drills are used in catalogue order, the next one each week,
// so a fault with two drills alternates them. Every week ends with the
// general drill (target bowling). A fault type with no drill (for example a
// bowling arm straighter than the pros') adds nothing but the general drill.
func BuildPlan(cat *Catalogue, faults []scoring.Fault) (Plan, error) {
	if len(faults) > MaxFocus {
		return Plan{}, fmt.Errorf("coach: a plan works on at most %d faults, not %d", MaxFocus, len(faults))
	}
	general, ok := cat.Get(GeneralDrill)
	if !ok {
		return Plan{}, fmt.Errorf("coach: no general drill")
	}
	p := Plan{Focus: []string{}}
	for _, f := range faults {
		p.Focus = append(p.Focus, FaultCode(f))
	}
	used := make([]int, len(faults)) // drills taken so far, per fault
	next := func(i int) (PlanDrill, bool) {
		ds := cat.For(FaultType(faults[i]))
		if len(ds) == 0 {
			return PlanDrill{}, false
		}
		d := ds[used[i]%len(ds)]
		used[i]++
		return PlanDrill{Code: d.Code, Name: d.Name, Description: d.Description, Dose: d.Dose, For: FaultCode(faults[i])}, true
	}
	schedule := [Weeks][]int{{0, 0}, {0, 1}, {1, 2}, {0, 1, 2}}
	for w, picks := range schedule {
		wk := Week{Week: w + 1, Focus: []string{}, Drills: []PlanDrill{}}
		for _, i := range picks {
			if i >= len(faults) {
				continue
			}
			d, ok := next(i)
			if !ok || slices.ContainsFunc(wk.Drills, func(x PlanDrill) bool { return x.Code == d.Code }) {
				continue
			}
			if !slices.Contains(wk.Focus, d.For) {
				wk.Focus = append(wk.Focus, d.For)
			}
			wk.Drills = append(wk.Drills, d)
		}
		wk.Drills = append(wk.Drills, PlanDrill{Code: general.Code, Name: general.Name, Description: general.Description, Dose: general.Dose})
		p.Weeks = append(p.Weeks, wk)
	}
	return p, nil
}
