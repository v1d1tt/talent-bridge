package coach

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestTextNums(t *testing.T) {
	cases := []struct {
		text string
		want []Num
	}{
		{"Your front knee is 142° at release.", []Num{{142, UnitDegrees}}},
		{"Pros: 158–171°.", []Num{{158, UnitDegrees}, {171, UnitDegrees}}},
		{"from 158 to 171 degrees", []Num{{158, UnitDegrees}, {171, UnitDegrees}}},
		{"a stride of 2.4 torso lengths", []Num{{2.4, UnitTorsoLengths}}},
		{"leans back −7°", []Num{{7, UnitDegrees}}},
		{"Score 52, up 11 points.", []Num{{52, ""}, {11, ""}}},
		{"twenty degrees and one drill", []Num{{20, UnitDegrees}, {1, ""}}},
		{"30% better", []Num{{30, unitPercent}}},
		{"someone often atones", nil}, // no number words inside other words
		{"Hip-shoulder separation, week 2", []Num{{2, ""}}},
	}
	for _, c := range cases {
		got := textNums(c.text)
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("textNums(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

// The template fallback is grounded on every eval session: the fallback can
// never show a number the scoring did not produce.
func TestTemplateIsGrounded(t *testing.T) {
	cat := testCatalogue(t)
	for name, s := range evalSessions(t) {
		reply, plan, err := Template(s, cat)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if ps := Check(reply, toolCalls(t, s, cat, plan.Focus), cat); len(ps) > 0 {
			t.Errorf("%s: template not grounded: %v", name, ps)
		}
	}
}

// grounded returns a reply that passes, and its run's tool calls.
func groundedReply(t *testing.T, name string) (Reply, []call, Session, *Catalogue) {
	t.Helper()
	cat := testCatalogue(t)
	s := evalSession(t, name)
	reply, plan, err := Template(s, cat)
	if err != nil {
		t.Fatal(err)
	}
	calls := toolCalls(t, s, cat, plan.Focus)
	if ps := Check(reply, calls, cat); len(ps) > 0 {
		t.Fatalf("baseline not grounded: %v", ps)
	}
	return reply, calls, s, cat
}

func rules(ps []Problem) []string {
	var out []string
	for _, p := range ps {
		if !slices.Contains(out, p.Rule) {
			out = append(out, p.Rule)
		}
	}
	return out
}

// unusedDegrees is a whole number of degrees no tool returned in the run.
func unusedDegrees(calls []call, from int) int {
	var values []Num
	for _, c := range calls {
		values = append(values, c.Result.(numbered).nums()...)
	}
	for v := from; ; v++ {
		if !grounded(Num{float64(v), UnitDegrees}, values) {
			return v
		}
	}
}

// The acceptance check of issue #7: a planted wrong number fails.
func TestPlantedWrongNumberFails(t *testing.T) {
	reply, calls, s, cat := groundedReply(t, "02-one-fault-first-session")
	you := Faults(s).Faults[0].You // 124
	wrong := unusedDegrees(calls, int(you)+1)
	reply.FixFirst.Note += fmt.Sprintf(" At release your front knee is %d°.", wrong) // the true value is 124°
	ps := Check(reply, calls, cat)
	if !slices.Equal(rules(ps), []string{RuleNumber}) || !strings.Contains(ps[0].Detail, fmt.Sprint(wrong)) {
		t.Errorf("planted %d°: got %v", wrong, ps)
	}
}

func TestGroundingRules(t *testing.T) {
	cases := []struct {
		name    string
		session string
		edit    func(r *Reply, calls *[]call)
		want    string
	}{
		{"made-up number in words", "02-one-fault-first-session", func(r *Reply, _ *[]call) {
			r.Summary += " Bowl ninety-nine balls."
		}, RuleNumber},
		{"a percentage", "02-one-fault-first-session", func(r *Reply, _ *[]call) {
			r.Weeks[0].Note += " This gets you 1% faster."
		}, RuleNumber},
		{"a degree value written as torso lengths", "02-one-fault-first-session", func(r *Reply, _ *[]call) {
			r.Summary = "Your stride is 124 torso lengths."
		}, RuleNumber},
		{"a computed difference", "02-one-fault-first-session", func(r *Reply, _ *[]call) {
			r.FixFirst.Note += " That is 34° short of the pros."
		}, RuleNumber},
		{"an invented drill", "01-three-faults-improving", func(r *Reply, _ *[]call) {
			r.Weeks[0].Drills = append(r.Weeks[0].Drills, "bumrah_hop")
		}, RuleDrill},
		{"a real drill from another week", "01-three-faults-improving", func(r *Reply, calls *[]call) {
			r.Weeks[0].Drills = []string{"towel_drill"}
		}, RuleDrill},
		{"fix first is not rank 1", "01-three-faults-improving", func(r *Reply, _ *[]call) {
			r.FixFirst.Fault, r.Others[0].Fault = r.Others[0].Fault, r.FixFirst.Fault
		}, RuleOrder},
		{"fix first is rank 2 and nothing else", "01-three-faults-improving", func(r *Reply, _ *[]call) {
			r.FixFirst.Fault, r.Others = r.Others[0].Fault, nil
		}, RuleOrder},
		{"others out of rank order", "01-three-faults-improving", func(r *Reply, _ *[]call) {
			r.Others[0], r.Others[1] = r.Others[1], r.Others[0]
		}, RuleOrder},
		{"a fault the session does not have", "02-one-fault-first-session", func(r *Reply, _ *[]call) {
			r.Others = []FaultNote{{Fault: "release.bowling_elbow", Note: "Bent arm."}}
		}, RuleOrder},
		{"a fault invented on a clean session", "03-no-fault", func(r *Reply, _ *[]call) {
			r.FixFirst.Fault = "release.front_knee"
		}, RuleOrder},
		{"no get_faults call", "02-one-fault-first-session", func(_ *Reply, calls *[]call) {
			*calls = (*calls)[1:]
		}, RuleTools},
		{"a week missing", "02-one-fault-first-session", func(r *Reply, _ *[]call) {
			r.Weeks = r.Weeks[:3]
		}, RuleFormat},
		{"a week twice", "02-one-fault-first-session", func(r *Reply, _ *[]call) {
			r.Weeks[3].Week = 1
		}, RuleFormat},
		{"an over-long note", "02-one-fault-first-session", func(r *Reply, _ *[]call) {
			r.FixFirst.Note = strings.Repeat("Brace the front leg. ", 40)
		}, RuleFormat},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reply, calls, _, cat := groundedReply(t, c.session)
			c.edit(&reply, &calls)
			if got := rules(Check(reply, calls, cat)); !slices.Contains(got, c.want) {
				t.Errorf("rules %v, want %s", got, c.want)
			}
		})
	}
}

// A number copied from any tool of the run is fine, with its unit: the
// distance to the closest pro (compare_to_pro), the days and the score
// change (get_history), a drill's dose (build_drill_plan).
func TestGroundedNumbersFromEveryTool(t *testing.T) {
	reply, calls, s, cat := groundedReply(t, "01-three-faults-improving")
	cmp, err := Compare(s, CompareArgs{Phase: "release", Metric: "trunk_lean"})
	if err != nil {
		t.Fatal(err)
	}
	calls = append(calls, call{ToolCompareToPro, cmp})
	h := History(s, HistoryArgs{})
	reply.Summary = fmt.Sprintf("Score %d, up %d since %d days ago. Closest pro: %s, %v° per frame.",
		s.Score, *h.ChangeSinceLast, h.Sessions[0].DaysAgo, cmp.ClosestPro, cmp.DistanceDegrees)
	reply.Weeks[0].Note = "Do 3 sets of 6 balls, three steps in."
	if ps := Check(reply, calls, cat); len(ps) > 0 {
		t.Errorf("got %v", ps)
	}
}
