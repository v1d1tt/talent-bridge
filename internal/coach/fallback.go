package coach

import (
	"fmt"
	"strconv"
	"strings"
)

// advice is what each fault type means and what to do: the same words as
// the result page's "Fix first" note (web/src/result/sheet.ts), with no
// number in them, so the template stays grounded.
var advice = map[string]string{
	"front_knee.low":               "Your front knee bends more than the pros' here. Land on a firm front leg and keep it braced through the ball: a braced front leg turns the run-up's speed into ball speed.",
	"front_knee.high":              "Your front leg is straighter than the pros' here. Let the knee give a little as the foot lands, then brace it.",
	"bowling_elbow.low":            "Your bowling arm is more bent than the pros' here. Keep the arm long through the action.",
	"bowling_elbow.high":           "Your bowling arm is straighter than the pros' here.",
	"trunk_lean.low":               "You stay more upright, or lean back further, than the pros here. Let the chest come forward over the front leg.",
	"trunk_lean.high":              "You lean further forward than the pros here. Stay taller until the front foot lands.",
	"hip_shoulder_separation.low":  "Your hips and shoulders turn together. The pros keep the shoulders turned more than the hips here.",
	"hip_shoulder_separation.high": "Your shoulders twist much more than your hips here. Coaches watch this twist because it loads the lower back; ask a coach to check it.",
	"stride_length.low":            "Your delivery stride is shorter than the pros'.",
	"stride_length.high":           "Your delivery stride is longer than the pros'.",
}

// Template is the template fallback (GLOSSARY): fixed coaching text built
// from the faults and the same plan builder the agent uses. It is what the
// athlete sees when the model is off, fails, times out or is not grounded.
// A test checks that it always passes the grounding check.
func Template(s Session, cat *Catalogue) (Reply, Plan, error) {
	faults := Faults(s)
	var focus []string
	for i, f := range faults.Faults {
		if i == MaxFocus {
			break
		}
		focus = append(focus, f.Code)
	}
	plan, err := DrillPlan(s, cat, PlanArgs{Focus: focus})
	if err != nil {
		return Reply{}, Plan{}, err
	}
	return ReplyFrom(faults, plan.Plan), plan.Plan, nil
}

// ReplyFrom writes the template reply from the get_faults and
// build_drill_plan results.
func ReplyFrom(faults FaultsResult, plan Plan) Reply {
	r := Reply{Others: []FaultNote{}}
	if len(faults.Faults) == 0 {
		r.Summary = fmt.Sprintf("Score %d. Every measured value is inside the pros' range.", faults.Score)
	} else {
		top := faults.Faults[0]
		r.Summary = fmt.Sprintf("Score %d. Fix first: %s at %s.", faults.Score, strings.ToLower(top.MetricName), strings.ToLower(top.PhaseName))
		// The page prints the fault's numbers above the note, so the note is
		// the advice alone.
		r.FixFirst = FaultNote{Fault: top.Code, Note: advice[top.Type]}
		for _, f := range faults.Faults[1:] {
			r.Others = append(r.Others, FaultNote{Fault: f.Code, Note: faultLine(f)})
		}
	}
	for _, w := range plan.Weeks {
		var names, codes []string
		for _, d := range w.Drills {
			names = append(names, d.Name)
			codes = append(codes, d.Code)
		}
		r.Weeks = append(r.Weeks, WeekNote{Week: w.Week, Drills: codes,
			Note: fmt.Sprintf("Week %d: %s.", w.Week, strings.Join(names, ", "))})
	}
	return r
}

// faultLine is "Front knee at release: you 142°, pros 158–171°."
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
	if lo == hi {
		return value(hi, unit)
	}
	if unit == UnitTorsoLengths {
		return fmt.Sprintf("%s to %s torso lengths", strconv.FormatFloat(lo, 'f', 1, 64), strconv.FormatFloat(hi, 'f', 1, 64))
	}
	return fmt.Sprintf("%s to %s°", strconv.FormatFloat(lo, 'f', 0, 64), strconv.FormatFloat(hi, 'f', 0, 64))
}
