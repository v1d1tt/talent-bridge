package coach

import (
	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// Drill groups: which kind of player a drill is for. A fault type means a
// different thing for a batter than for a bowler (a bent front knee), so a
// drill fixes a fault type only within its group.
const (
	GroupFast    = "fast"
	GroupSpin    = "spin"
	GroupBatting = "batting"
)

// GroupOf is the drill group of a shot.
func GroupOf(shotCode string) string {
	switch shotCode {
	case "fast_bowling":
		return GroupFast
	case "off_spin", "leg_spin":
		return GroupSpin
	}
	if sh, ok := scoring.ShotByCode(shotCode); ok && sh.Discipline == scoring.Bowling {
		return GroupFast
	}
	return GroupBatting
}

// MaxDrills is how many drills the coach shows under one fault.
const MaxDrills = 2

// DrillView is one drill as the athlete sees it under a fault.
type DrillView struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Dose        string `json:"dose"` // how much one practice is, not a schedule
}

// FaultDrills are the drills for one fault.
type FaultDrills struct {
	Fault  string      `json:"fault"` // fault code
	Drills []DrillView `json:"drills"`
}

// DrillsFor picks the drills for each fault, only from the catalogue: the
// first MaxDrills drills of the fault's group that fix its fault type, in
// catalogue order. It is plain code, not the model. A fault type with no
// drill (for example a bowling arm straighter than the pros') gets none.
// The athlete decides when and how often to practise (owner, 2026-11-30:
// no schedule).
func DrillsFor(cat *Catalogue, group string, faults []scoring.Fault) []FaultDrills {
	out := []FaultDrills{}
	for _, f := range faults {
		fd := FaultDrills{Fault: FaultCode(f), Drills: []DrillView{}}
		for _, d := range cat.For(group, FaultType(f)) {
			if len(fd.Drills) == MaxDrills {
				break
			}
			fd.Drills = append(fd.Drills, DrillView{Code: d.Code, Name: d.Name, Description: d.Description, Dose: d.Dose})
		}
		out = append(out, fd)
	}
	return out
}
