package scoring

// Discipline is batting or bowling (GLOSSARY).
type Discipline string

const (
	Batting Discipline = "batting"
	Bowling Discipline = "bowling"
)

// Contact rules: how a batting shot's contact frame is found. There is no
// bat or ball in a pose sequence, so contact is read from the hands.
type contactRule int

const (
	// swingBottom: the lowest point of the hands' swing after the stride.
	// A straight bat (drives, defence, flick) and a bat coming down from
	// high (cut, sweeps) meet the ball near the bottom of the swing.
	swingBottom contactRule = iota
	// handsForward: the hands' furthest point toward the bowler after the
	// stride. A horizontal bat (pull, hook) swings at about chest height,
	// so the hands do not dip; they meet the ball in front of the body.
	handsForward
)

// Shot is one shot of the shots table (migration 00004) with the rules
// that score it.
type Shot struct {
	Code       string
	Discipline Discipline
	// minStride: bowling only. A stride in a side-on clip puts the ankles
	// at least this many torso lengths apart.
	minStride float64
	// contact: batting only.
	contact contactRule
}

// Shots is the shot list, in the order of the shots table. Every shot has
// phase rules and a sheet for both views; a shot + view is still offered
// only when its shot gate is open (3+ references and a passing
// leave-one-pro-out test).
//
// Spin bowlers take a shorter delivery stride than fast bowlers, so their
// side-on stride starts at 1.2 torso lengths instead of 1.5. Like every
// rule of a shot with no references yet, it is a first value from how the
// action looks, to be checked when references arrive (docs/learning/06.md).
// Group is what the athlete says they film, before detection (GLOSSARY:
// shot group): batting, pace bowling or spin bowling. Detection picks the
// shot only among the sets of that group, because the pose alone does not
// tell pace from spin well enough (docs/learning/detection-groups.md).
type Group string

const (
	GroupBatting Group = "batting"
	GroupPace    Group = "pace"
	GroupSpin    Group = "spin"
)

// Group is the shot's group: fast bowling is pace, off and leg spin are
// spin, every batting shot is batting.
func (s Shot) Group() Group {
	switch {
	case s.Discipline == Batting:
		return GroupBatting
	case s.Code == "fast_bowling":
		return GroupPace
	default:
		return GroupSpin
	}
}

// InGroup keeps the sets whose shot is in group g.
func InGroup(sets []Set, g Group) []Set {
	var out []Set
	for _, set := range sets {
		if set.Shot.Group() == g {
			out = append(out, set)
		}
	}
	return out
}

var Shots = []Shot{
	{Code: "fast_bowling", Discipline: Bowling, minStride: MinStride},
	{Code: "off_spin", Discipline: Bowling, minStride: 1.2},
	{Code: "leg_spin", Discipline: Bowling, minStride: 1.2},
	{Code: "forward_defence", Discipline: Batting, contact: swingBottom},
	{Code: "backward_defence", Discipline: Batting, contact: swingBottom},
	{Code: "straight_drive", Discipline: Batting, contact: swingBottom},
	{Code: "cover_drive", Discipline: Batting, contact: swingBottom},
	{Code: "on_drive", Discipline: Batting, contact: swingBottom},
	{Code: "lofted_drive", Discipline: Batting, contact: swingBottom},
	{Code: "cut", Discipline: Batting, contact: swingBottom},
	{Code: "pull", Discipline: Batting, contact: handsForward},
	{Code: "hook", Discipline: Batting, contact: handsForward},
	{Code: "flick", Discipline: Batting, contact: swingBottom},
	{Code: "sweep", Discipline: Batting, contact: swingBottom},
	{Code: "reverse_sweep", Discipline: Batting, contact: swingBottom},
}

// ShotByCode finds a shot of the list.
func ShotByCode(code string) (Shot, bool) {
	for _, s := range Shots {
		if s.Code == code {
			return s, true
		}
	}
	return Shot{}, false
}

// Views are the two camera angles, in sheet order.
var Views = []View{SideOn, FrontOn}

// PhaseNames are the shot's phases in time order (GLOSSARY: phase).
func (s Shot) PhaseNames() []string {
	if s.Discipline == Batting {
		return BattingPhases
	}
	return BowlingPhases
}
