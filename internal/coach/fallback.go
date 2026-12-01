package coach

import (
	"fmt"
	"strconv"
	"strings"
)

// advice is what each fault type means and which way to fix it, per drill
// group. It has no number in it, so the template stays grounded. The fast
// bowling side-on words are the result page's (web/src/result/sheet.ts);
// the rest were reviewed by the owner on 2026-11-30. Spin uses the bowling
// words unless it has its own.
var advice = map[string]string{
	// Bowling (fast; spin falls back to these).
	"bowling:front_knee.low":               "Your front knee bends more than the pros' here. Land on a firm front leg and keep it braced through the ball: a braced front leg turns the run-up's speed into ball speed.",
	"bowling:front_knee.high":              "Your front leg is straighter than the pros' here. Let the knee give a little as the foot lands, then brace it.",
	"bowling:bowling_elbow.low":            "Your bowling arm is more bent than the pros' here. Keep the arm long through the action.",
	"bowling:bowling_elbow.high":           "Your bowling arm is straighter than the pros' here.",
	"bowling:trunk_lean.low":               "You stay more upright, or lean back further, than the pros here. Let the chest come forward over the front leg.",
	"bowling:trunk_lean.high":              "You lean further forward than the pros here. Stay taller until the front foot lands.",
	"bowling:hip_shoulder_separation.low":  "Your hips and shoulders turn together. The pros keep the shoulders turned more than the hips here.",
	"bowling:hip_shoulder_separation.high": "Your shoulders twist much more than your hips here. Coaches watch this twist because it loads the lower back; ask a coach to check it.",
	"bowling:stride_length.low":            "Your delivery stride is shorter than the pros'.",
	"bowling:stride_length.high":           "Your delivery stride is longer than the pros'.",
	"bowling:side_lean.high":               "You lean further to the side than the pros here (falling away). Keep the head over the front foot and the chest tall.",
	"bowling:side_lean.low":                "You lean toward the bowling arm more than the pros here. Stay upright through the crease.",
	"bowling:arm_angle.high":               "Your bowling arm is lower (rounder) than the pros' here. Bring it up past the ear.",
	"bowling:arm_angle.low":                "Your bowling arm is more upright than the pros' here; check the arm path stays natural.",
	"bowling:head_position.high":           "Your head falls further to the non-bowling side than the pros'. Keep it upright and over the front foot.",
	"bowling:head_position.low":            "Your head is further to the bowling side than the pros'. Keep the eyes level and the head over the front foot.",
	// Spin: only what differs from fast bowling.
	"spin:front_knee.low": "Your front knee bends more than the pros' here. Land on a firm front leg and pivot over it: a braced front leg gives control and spin.",

	// Batting.
	"batting:stance_width.low":             "Your stance is narrower than the pros'. Set the feet about shoulder-width apart.",
	"batting:stance_width.high":            "Your stance is wider than the pros'. Set the feet about shoulder-width apart.",
	"batting:trunk_lean.low":               "You stay more upright, or lean back, than the pros here. Get the head and chest forward toward the ball.",
	"batting:trunk_lean.high":              "You lean further forward than the pros here. Stay balanced with the head over your feet.",
	"batting:head_position.low":            "Your head is further back than the pros' here. Get it forward over the front knee.",
	"batting:head_position.high":           "Your head is further forward than the pros' here. Keep it over the front knee, not past it.",
	"batting:stride_length.low":            "Your stride is shorter than the pros'. Step to where the ball pitches, no further.",
	"batting:stride_length.high":           "Your stride is longer than the pros'. Step to where the ball pitches, no further.",
	"batting:front_knee.low":               "Your front knee bends more than the pros' here. Keep a firm base through the shot.",
	"batting:front_knee.high":              "Your front leg is straighter than the pros' here. Bend the knee and get it over the ball.",
	"batting:front_elbow.low":              "Your front elbow is more bent than the pros' here. Lead with a high front elbow.",
	"batting:front_elbow.high":             "Your front arm is straighter than the pros' here. Keep the elbow high but relaxed.",
	"batting:hip_shoulder_separation.low":  "Your shoulders and hips turn together more than the pros'. At contact, point the front shoulder down the pitch.",
	"batting:hip_shoulder_separation.high": "Your shoulders and hips turn together less than the pros'. At contact, point the front shoulder down the pitch.",
	"batting:side_lean.low":                "You fall to the leg side more than the pros. Keep the weight under the head.",
	"batting:side_lean.high":               "You fall to the off side more than the pros. Keep the weight under the head.",
}

// adviceFor is the server's advice for a fault type in a drill group.
func adviceFor(group, faultType string) string {
	if a, ok := advice[group+":"+faultType]; ok {
		return a
	}
	if group == GroupFast || group == GroupSpin {
		return advice["bowling:"+faultType]
	}
	return ""
}

// Template is the template fallback (GLOSSARY): fixed coaching text built
// from the faults, with the same drills the agent's get_drills gives. It is
// what the athlete sees when the model is off, fails, times out or is not
// grounded. A test checks that it always passes the grounding check.
func Template(s Session, cat *Catalogue) (Reply, []FaultDrills) {
	drills := Drills(s, cat)
	return ReplyFrom(Faults(s), drills), drills.Faults
}

// ReplyFrom writes the template reply from the get_faults and get_drills
// results.
func ReplyFrom(faults FaultsResult, drills DrillsResult) Reply {
	codes := map[string][]string{}
	for _, fd := range drills.Faults {
		for _, d := range fd.Drills {
			codes[fd.Fault] = append(codes[fd.Fault], d.Code)
		}
	}
	r := Reply{Others: []FaultNote{}}
	if len(faults.Faults) == 0 {
		r.Summary = fmt.Sprintf("Score %d. Every measured value is inside the pros' range.", faults.Score)
		return r
	}
	top := faults.Faults[0]
	r.Summary = fmt.Sprintf("Score %d. Fix first: %s at %s.", faults.Score, strings.ToLower(top.MetricName), strings.ToLower(top.PhaseName))
	// The page prints the fault's numbers above the note, so the note is
	// the advice alone.
	r.FixFirst = FaultNote{Fault: top.Code, Note: top.Advice, Drills: codes[top.Code]}
	for _, f := range faults.Faults[1:] {
		r.Others = append(r.Others, FaultNote{Fault: f.Code, Note: faultLine(f), Drills: codes[f.Code]})
	}
	return r
}

// faultLine is "Front knee at release: you 142°, pros 158 to 171°."
func faultLine(f FaultView) string {
	return fmt.Sprintf("%s at %s: you %s, pros %s.", f.MetricName, strings.ToLower(f.PhaseName), value(f.You, f.Unit), span(f.ProsLow, f.ProsHigh, f.Unit))
}

func value(v float64, unit string) string {
	if unit == UnitTorsoLengths {
		return strconv.FormatFloat(v, 'f', 1, 64) + " torso lengths"
	}
	return strconv.FormatFloat(v, 'f', 0, 64) + "°"
}

func span(lo, hi float64, unit string) string {
	// Equal once printed (2.6 and 3.4 both print as 3°): one value, not "3 to 3°".
	if value(lo, unit) == value(hi, unit) {
		return value(hi, unit)
	}
	if unit == UnitTorsoLengths {
		return fmt.Sprintf("%s to %s torso lengths", strconv.FormatFloat(lo, 'f', 1, 64), strconv.FormatFloat(hi, 'f', 1, 64))
	}
	return fmt.Sprintf("%s to %s°", strconv.FormatFloat(lo, 'f', 0, 64), strconv.FormatFloat(hi, 'f', 0, 64))
}
