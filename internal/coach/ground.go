package coach

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Grounding check rules (GLOSSARY: grounding check).
const (
	RuleTools  = "tools"       // the reply needs get_faults and build_drill_plan first
	RuleNumber = "number"      // every number equals a tool value (with its unit)
	RuleDrill  = "drill"       // drills only from this run's plan, which comes from the catalogue
	RuleOrder  = "fault_order" // faults in the scoring's rank order
	RuleFormat = "format"      // four week notes, sane lengths
)

// Problem is one failed rule.
type Problem struct {
	Rule   string `json:"rule"`
	Detail string `json:"detail"`
}

func (p Problem) String() string { return p.Rule + ": " + p.Detail }

// Text limits, in characters.
const (
	maxSummary = 300
	maxNote    = 600
)

// Check is the grounding check on a reply, against the tool calls of its
// run. An empty result means the reply may be shown.
//
//  1. tools: get_faults and build_drill_plan were called (the reply can
//     know the faults and the plan only from them).
//  2. number: every number in the text (digits or a number word) equals a
//     value some tool returned in this run. A number written with "°" or
//     "degrees" must equal a value in degrees; with "torso lengths", one in
//     torso lengths; with "%", nothing (no tool returns a percentage). The
//     sign is not compared ("leans back 7°" for -7). Known limit: a wrong
//     number that happens to equal another tool value of the same unit
//     passes.
//  3. drill: each week note names only drills of that week of the plan, and
//     the plan's drills are all in the catalogue. Known limit: a drill made
//     up in free text, with no code, is not caught; the practice log shows
//     the tool's plan, never the text, so it cannot reach the log.
//  4. fault_order: fix_first is the rank 1 fault, the others follow in rank
//     order, each once, and every code is a fault of this session.
//  5. format: one note for each of weeks 1-4, and length limits.
func Check(reply Reply, calls []call, cat *Catalogue) []Problem {
	var ps []Problem
	add := func(rule, format string, args ...any) {
		ps = append(ps, Problem{rule, fmt.Sprintf(format, args...)})
	}

	var faults *FaultsResult
	var plan *PlanResult
	var values []Num
	for _, c := range calls {
		switch res := c.Result.(type) {
		case FaultsResult:
			faults = &res
		case PlanResult:
			plan = &res // the last plan counts
		}
		if n, ok := c.Result.(numbered); ok {
			values = append(values, n.nums()...)
		}
	}
	if faults == nil {
		add(RuleTools, "call %s before submitting", ToolGetFaults)
	}
	if plan == nil {
		add(RuleTools, "call %s before submitting", ToolBuildDrillPlan)
	}

	// number
	for _, t := range reply.texts() {
		for _, n := range textNums(t.text) {
			if !grounded(n, values) {
				add(RuleNumber, "%s: %s is not a value from a tool result", t.where, formatNum(n))
			}
		}
	}

	// fault_order
	if faults != nil {
		rank := map[string]int{}
		for _, f := range faults.Faults {
			rank[f.Code] = f.Rank
		}
		switch {
		case len(faults.Faults) == 0 && reply.FixFirst.Fault != "":
			add(RuleOrder, "fix_first names %q, but the session has no fault", reply.FixFirst.Fault)
		case len(faults.Faults) > 0 && reply.FixFirst.Fault != faults.Faults[0].Code:
			add(RuleOrder, "fix_first must be the rank 1 fault %q, not %q", faults.Faults[0].Code, reply.FixFirst.Fault)
		}
		last := 1
		for _, o := range reply.Others {
			r, ok := rank[o.Fault]
			switch {
			case !ok:
				add(RuleOrder, "%q is not a fault code of this session", o.Fault)
			case r <= last:
				add(RuleOrder, "%q (rank %d) is out of rank order or repeated", o.Fault, r)
			default:
				last = r
			}
		}
	}

	// drill
	if plan != nil {
		for _, w := range plan.Weeks {
			for _, d := range w.Drills {
				if _, ok := cat.Get(d.Code); !ok {
					add(RuleDrill, "week %d: %q is not in the drill catalogue", w.Week, d.Code)
				}
			}
		}
	}
	weeks := map[int]bool{}
	for _, w := range reply.Weeks {
		if w.Week < 1 || w.Week > Weeks || weeks[w.Week] {
			add(RuleFormat, "week %d is not one of weeks 1 to %d, once each", w.Week, Weeks)
			continue
		}
		weeks[w.Week] = true
		for _, code := range w.Drills {
			if _, ok := cat.Get(code); !ok {
				add(RuleDrill, "week %d: %q is not in the drill catalogue", w.Week, code)
				continue
			}
			if plan != nil && !slices.ContainsFunc(plan.Weeks[w.Week-1].Drills, func(d PlanDrill) bool { return d.Code == code }) {
				add(RuleDrill, "week %d: %q is not in that week of the plan", w.Week, code)
			}
		}
	}

	// format
	if len(weeks) != Weeks {
		add(RuleFormat, "write one note for each of weeks 1 to %d", Weeks)
	}
	if strings.TrimSpace(reply.Summary) == "" || len(reply.Summary) > maxSummary {
		add(RuleFormat, "summary must be 1 to %d characters", maxSummary)
	}
	for _, t := range reply.texts() {
		if t.where != "summary" && len(t.text) > maxNote {
			add(RuleFormat, "%s is longer than %d characters", t.where, maxNote)
		}
	}
	if faults != nil && len(faults.Faults) > 0 && strings.TrimSpace(reply.FixFirst.Note) == "" {
		add(RuleFormat, "fix_first needs a note")
	}
	return ps
}

type located struct{ where, text string }

func (r Reply) texts() []located {
	out := []located{{"summary", r.Summary}, {"fix_first", r.FixFirst.Note}}
	for i, o := range r.Others {
		out = append(out, located{fmt.Sprintf("others[%d]", i), o.Note})
	}
	for _, w := range r.Weeks {
		out = append(out, located{fmt.Sprintf("week %d", w.Week), w.Note})
	}
	return out
}

func grounded(n Num, values []Num) bool {
	if n.Unit == unitPercent {
		return false
	}
	for _, v := range values {
		if math.Abs(math.Abs(n.V)-math.Abs(v.V)) < 1e-6 && (n.Unit == "" || n.Unit == v.Unit) {
			return true
		}
	}
	return false
}

func formatNum(n Num) string {
	s := strconv.FormatFloat(n.V, 'f', -1, 64)
	if n.Unit != "" {
		s += " " + n.Unit
	}
	return s
}

const unitPercent = "percent"

var (
	// A number: digits with an optional decimal part, or a number word.
	// Digits inside a word ("3D", "x2") count too, on purpose: a number is
	// a number.
	numRe = regexp.MustCompile(`(?i)\d+(?:\.\d+)?|\b(?:zero|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|seventeen|eighteen|nineteen|twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety|hundred)\b`)
	// What may follow a number to give it a unit.
	unitRe = regexp.MustCompile(`(?i)^\s*(°|degrees?\b|torso[ -]lengths?\b|%|per ?cent\b)`)
	// A range joiner: "158–171°", "158 to 171 degrees".
	rangeRe = regexp.MustCompile(`(?i)^\s*(?:-|–|—|to)\s*`)
)

var numberWords = map[string]float64{
	"zero": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9,
	"ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14, "fifteen": 15, "sixteen": 16,
	"seventeen": 17, "eighteen": 18, "nineteen": 19, "twenty": 20, "thirty": 30, "forty": 40, "fifty": 50,
	"sixty": 60, "seventy": 70, "eighty": 80, "ninety": 90, "hundred": 100,
}

// textNums finds the numbers in a text, each with the unit written after it
// (or after the end of its range).
func textNums(s string) []Num {
	locs := numRe.FindAllStringIndex(s, -1)
	out := make([]Num, len(locs))
	for i, l := range locs {
		tok := strings.ToLower(s[l[0]:l[1]])
		v, ok := numberWords[tok]
		if !ok {
			v, _ = strconv.ParseFloat(tok, 64)
		}
		out[i] = Num{V: v, Unit: unitAt(s[l[1]:])}
	}
	// "158–171°": the first number of a range takes the unit of the second.
	for i := len(locs) - 2; i >= 0; i-- {
		if out[i].Unit == "" {
			if m := rangeRe.FindString(s[locs[i][1]:]); m != "" && locs[i][1]+len(m) == locs[i+1][0] {
				out[i].Unit = out[i+1].Unit
			}
		}
	}
	return out
}

func unitAt(rest string) string {
	m := unitRe.FindStringSubmatch(rest)
	if m == nil {
		return ""
	}
	switch u := strings.ToLower(m[1]); {
	case u == "°" || strings.HasPrefix(u, "degree"):
		return UnitDegrees
	case strings.HasPrefix(u, "torso"):
		return UnitTorsoLengths
	default:
		return unitPercent
	}
}
