package coach

import (
	"fmt"
	"slices"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/functiontool"

	"github.com/v1d1tt/talent-bridge/internal/scoring"
)

// Tool names (GLOSSARY: tool).
const (
	ToolGetFaults      = "get_faults"
	ToolGetHistory     = "get_history"
	ToolCompareToPro   = "compare_to_pro"
	ToolBuildDrillPlan = "build_drill_plan"
	ToolSubmit         = "submit_coaching"
)

// Num is one number a tool returned, with its unit ("" for a plain number:
// a score, a count, a week, a dose).
type Num struct {
	V    float64
	Unit string
}

// numbered is a tool result that can list its numbers for the grounding check.
type numbered interface{ nums() []Num }

// ---- get_faults ----

// NoArgs is the input of a tool that takes none.
type NoArgs struct{}

// FaultView is one fault as the agent sees it: rounded, named, ranked.
type FaultView struct {
	Rank       int     `json:"rank"`
	Code       string  `json:"code" jsonschema:"fault code: phase.metric"`
	Type       string  `json:"type" jsonschema:"fault type: metric.low or metric.high"`
	PhaseName  string  `json:"phase_name"`
	MetricName string  `json:"metric_name"`
	You        float64 `json:"you"`
	ProsLow    float64 `json:"pros_low"`
	ProsHigh   float64 `json:"pros_high"`
	Unit       string  `json:"unit"`
	// Advice is the server's own words on what the fault means and which
	// way to fix it (the template's advice). A live run showed a model
	// reversing a fix (more shoulder turn for a twist that is already too
	// large); the grounding check cannot see meaning, so the direction comes
	// from the server.
	Advice string `json:"advice,omitempty"`
}

// FaultsResult is what get_faults returns.
type FaultsResult struct {
	Shot       string      `json:"shot"`
	Score      int         `json:"score"`
	FaultCount int         `json:"fault_count"`
	Faults     []FaultView `json:"faults"`
}

func (r FaultsResult) nums() []Num {
	out := []Num{{float64(r.Score), ""}, {float64(r.FaultCount), ""}}
	for _, f := range r.Faults {
		out = append(out, Num{float64(f.Rank), ""}, Num{f.You, f.Unit}, Num{f.ProsLow, f.Unit}, Num{f.ProsHigh, f.Unit})
	}
	return out
}

// Faults is the get_faults result for a session.
func Faults(s Session) FaultsResult {
	r := FaultsResult{Shot: s.Shot, Score: s.Score, FaultCount: len(s.Faults), Faults: []FaultView{}}
	for i, f := range s.Faults {
		r.Faults = append(r.Faults, FaultView{
			Rank: i + 1, Code: FaultCode(f), Type: FaultType(f),
			PhaseName: phaseNames[f.Phase], MetricName: metricNames[f.Metric],
			You: round(f.Metric, f.Value), ProsLow: round(f.Metric, f.Lo), ProsHigh: round(f.Metric, f.Hi),
			Unit: unitOf(f.Metric), Advice: advice[FaultType(f)],
		})
	}
	return r
}

// ---- get_history ----

// HistoryArgs is the input of get_history.
type HistoryArgs struct {
	Limit int `json:"limit,omitempty" jsonschema:"how many earlier sessions, newest first: 1 to 10 (default 5)"`
}

// HistoryResult is what get_history returns.
type HistoryResult struct {
	Count    int    `json:"count"`
	Sessions []Past `json:"sessions"`
	// ChangeSinceLast is this session's score minus the last one's; absent
	// with no earlier session.
	ChangeSinceLast *int `json:"change_since_last,omitempty"`
}

func (r HistoryResult) nums() []Num {
	out := []Num{{float64(r.Count), ""}}
	for _, p := range r.Sessions {
		out = append(out, Num{float64(p.DaysAgo), ""}, Num{float64(p.Score), ""})
	}
	if r.ChangeSinceLast != nil {
		out = append(out, Num{float64(*r.ChangeSinceLast), ""})
	}
	return out
}

// History is the get_history result.
func History(s Session, a HistoryArgs) HistoryResult {
	n := a.Limit
	if n <= 0 {
		n = 5
	}
	n = min(n, 10, len(s.History))
	r := HistoryResult{Count: n, Sessions: slices.Clone(s.History[:n])}
	if r.Sessions == nil {
		r.Sessions = []Past{}
	}
	if len(s.History) > 0 {
		d := s.Score - s.History[0].Score
		r.ChangeSinceLast = &d
	}
	return r
}

// ---- compare_to_pro ----

// CompareArgs is the input of compare_to_pro.
type CompareArgs struct {
	Phase  string `json:"phase" jsonschema:"a phase of this session's sheet"`
	Metric string `json:"metric" jsonschema:"a metric of this session's sheet"`
}

// ProDistance is one pro and the DTW distance to the athlete.
type ProDistance struct {
	Player          string  `json:"player"`
	DistanceDegrees float64 `json:"distance_degrees"`
}

// CompareResult is what compare_to_pro returns: the closest pro, and one
// cell of the sheet against the pros' range.
type CompareResult struct {
	ClosestPro      string        `json:"closest_pro"`
	DistanceDegrees float64       `json:"distance_degrees"`
	AllPros         []ProDistance `json:"all_pros"`
	PhaseName       string        `json:"phase_name"`
	MetricName      string        `json:"metric_name"`
	// ReadHere is false when the sheet does not read this metric at this
	// phase; Measured is false when a joint was hidden.
	ReadHere bool    `json:"read_here"`
	Measured bool    `json:"measured"`
	You      float64 `json:"you,omitempty"`
	ProsLow  float64 `json:"pros_low,omitempty"`
	ProsHigh float64 `json:"pros_high,omitempty"`
	Unit     string  `json:"unit"`
	InRange  bool    `json:"in_range"`
}

func (r CompareResult) nums() []Num {
	out := []Num{{r.DistanceDegrees, UnitDegrees}}
	for _, p := range r.AllPros {
		out = append(out, Num{p.DistanceDegrees, UnitDegrees})
	}
	if r.Measured {
		out = append(out, Num{r.You, r.Unit}, Num{r.ProsLow, r.Unit}, Num{r.ProsHigh, r.Unit})
	}
	return out
}

// Compare is the compare_to_pro result. An unknown phase or metric is an
// error, which ADK hands back to the model so it can correct the call.
func Compare(s Session, a CompareArgs) (CompareResult, error) {
	phases, metrics := s.axes()
	if !slices.Contains(phases, a.Phase) || !slices.Contains(metrics, a.Metric) {
		return CompareResult{}, fmt.Errorf("unknown phase or metric: phase is one of %v, metric one of %v", phases, metrics)
	}
	r := CompareResult{PhaseName: phaseNames[a.Phase], MetricName: metricNames[a.Metric], Unit: unitOf(a.Metric), AllPros: []ProDistance{}}
	for i, m := range s.Matches {
		if i == 0 {
			r.ClosestPro, r.DistanceDegrees = m.Player, round1(m.Cost)
		}
		r.AllPros = append(r.AllPros, ProDistance{m.Player, round1(m.Cost)})
	}
	for _, m := range s.Sheet {
		if m.Phase != a.Phase || m.Metric != a.Metric {
			continue
		}
		r.ReadHere = true
		if m.Seen && m.Ranged {
			r.Measured = true
			r.You, r.ProsLow, r.ProsHigh = round(a.Metric, m.Value.Value), round(a.Metric, m.Lo), round(a.Metric, m.Hi)
			r.InRange = !m.Fault
		}
	}
	return r, nil
}

// ---- build_drill_plan ----

// PlanArgs is the input of build_drill_plan.
type PlanArgs struct {
	Focus []string `json:"focus" jsonschema:"1 to 3 fault codes from get_faults, most important first; empty only when there is no fault"`
}

// PlanResult is what build_drill_plan returns.
type PlanResult struct {
	Plan
}

func (r PlanResult) nums() []Num {
	var out []Num
	for _, w := range r.Weeks {
		out = append(out, Num{float64(w.Week), ""})
		for _, d := range w.Drills {
			out = append(out, textNums(d.Description)...)
			out = append(out, textNums(d.Dose)...)
		}
	}
	return append(out, Num{Weeks, ""})
}

// DrillPlan is the build_drill_plan result: the faults must be the
// session's, without repeats.
func DrillPlan(s Session, cat *Catalogue, a PlanArgs) (PlanResult, error) {
	if len(s.Faults) > 0 && len(a.Focus) == 0 {
		return PlanResult{}, fmt.Errorf("focus must name 1 to %d fault codes from get_faults", MaxFocus)
	}
	if len(a.Focus) > MaxFocus {
		return PlanResult{}, fmt.Errorf("focus may name at most %d fault codes", MaxFocus)
	}
	var faults []scoring.Fault
	for _, code := range a.Focus {
		i := slices.IndexFunc(s.Faults, func(f scoring.Fault) bool { return FaultCode(f) == code })
		if i < 0 {
			return PlanResult{}, fmt.Errorf("%q is not a fault code of this session; call get_faults", code)
		}
		if slices.ContainsFunc(faults, func(f scoring.Fault) bool { return FaultCode(f) == code }) {
			return PlanResult{}, fmt.Errorf("%q is named twice", code)
		}
		faults = append(faults, s.Faults[i])
	}
	p, err := BuildPlan(cat, faults)
	return PlanResult{p}, err
}

// ---- submit_coaching ----

// Reply is the coach agent's answer, handed in through submit_coaching.
// Every text field is checked by the grounding check.
type Reply struct {
	Summary  string      `json:"summary" jsonschema:"one or two sentences: the score and the one thing to fix first"`
	FixFirst FaultNote   `json:"fix_first" jsonschema:"the rank 1 fault (empty fault code when there is no fault)"`
	Others   []FaultNote `json:"others" jsonschema:"other faults worth a line, in rank order"`
	Weeks    []WeekNote  `json:"weeks" jsonschema:"one note per week of the plan, weeks 1 to 4"`
}

// FaultNote explains one fault.
type FaultNote struct {
	Fault string `json:"fault" jsonschema:"fault code from get_faults"`
	Note  string `json:"note" jsonschema:"what is wrong, why it matters, what to do"`
}

// WeekNote is the coach's note on one week of the plan.
type WeekNote struct {
	Week   int      `json:"week"`
	Drills []string `json:"drills" jsonschema:"codes of the drills this note talks about, from that week of the plan"`
	Note   string   `json:"note"`
}

// SubmitResult is what submit_coaching returns.
type SubmitResult struct {
	Accepted bool     `json:"accepted"`
	Problems []string `json:"problems,omitempty"`
}

// ---- the run ----

// call is one tool call of a run, kept for the grounding check and the eval.
type call struct {
	Tool   string
	Result any // nil when the tool returned an error
}

// run is the state of one coach run: the session the tools read, and every
// tool call so far. ADK may run several tool calls of one model turn at
// once, so it is guarded by a mutex.
type run struct {
	s   Session
	cat *Catalogue

	mu        sync.Mutex
	calls     []call
	submitted *Reply
	accepted  bool
	attempts  int
}

func (r *run) record(name string, result any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call{name, result})
}

func (r *run) snapshot() []call {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// MaxSubmits is how often the agent may hand in an answer: the first try,
// plus one repair after the grounding check lists its problems.
const MaxSubmits = 2

// tools builds the run's typed tools with functiontool.New. Each tool's
// input and output JSON schemas come from its Go types.
func (r *run) tools() ([]tool.Tool, error) {
	compareSchema, err := jsonschema.For[CompareArgs](nil)
	if err != nil {
		return nil, err
	}
	// The enums are this session's own sheet: the model sees exactly the
	// phases and metrics it may ask about.
	phases, metrics := r.s.axes()
	compareSchema.Properties["phase"].Enum = toAny(phases)
	compareSchema.Properties["metric"].Enum = toAny(metrics)

	var out []tool.Tool
	add := func(t tool.Tool, err error) error {
		if err == nil {
			out = append(out, t)
		}
		return err
	}
	errs := []error{
		add(functiontool.New(functiontool.Config{Name: ToolGetFaults,
			Description: "The session's score and its faults, ranked by the scoring (rank 1 = fix first), with the athlete's value and the pros' range, rounded as shown to the athlete."},
			func(_ agent.Context, _ NoArgs) (FaultsResult, error) {
				res := Faults(r.s)
				r.record(ToolGetFaults, res)
				return res, nil
			})),
		add(functiontool.New(functiontool.Config{Name: ToolGetHistory,
			Description: "The athlete's earlier scored sessions of this shot, newest first: days ago, score, top fault code; and the change in score since the last one."},
			func(_ agent.Context, a HistoryArgs) (HistoryResult, error) {
				res := History(r.s, a)
				r.record(ToolGetHistory, res)
				return res, nil
			})),
		add(functiontool.New(functiontool.Config{Name: ToolCompareToPro, InputSchema: compareSchema,
			Description: "The closest pro and the DTW distance to every pro, plus one cell of the sheet (a metric at a phase): the athlete's value against the pros' range."},
			func(_ agent.Context, a CompareArgs) (CompareResult, error) {
				res, err := Compare(r.s, a)
				if err == nil {
					r.record(ToolCompareToPro, res)
				}
				return res, err
			})),
		add(functiontool.New(functiontool.Config{Name: ToolBuildDrillPlan,
			Description: "Builds the 4-week drill plan from the fixed drill catalogue for 1 to 3 fault codes. The plan is final: explain it, do not change it."},
			func(_ agent.Context, a PlanArgs) (PlanResult, error) {
				res, err := DrillPlan(r.s, r.cat, a)
				if err == nil {
					r.record(ToolBuildDrillPlan, res)
				}
				return res, err
			})),
		add(functiontool.New(functiontool.Config{Name: ToolSubmit,
			Description: "Hand in the final coaching. The server checks it: every number must be copied from a tool result, drills must come from the plan, faults in rank order. If it is not accepted, fix the listed problems and submit once more."},
			func(ctx agent.Context, reply Reply) (SubmitResult, error) { return r.submit(ctx, reply), nil })),
	}
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *run) submit(ctx agent.Context, reply Reply) SubmitResult {
	r.mu.Lock()
	r.attempts++
	attempt := r.attempts
	r.mu.Unlock()
	if attempt > MaxSubmits {
		ctx.Actions().SkipSummarization = true
		return SubmitResult{Problems: []string{"no more submissions"}}
	}
	problems := Check(reply, r.snapshot(), r.cat)
	r.mu.Lock()
	r.submitted = &reply
	r.accepted = len(problems) == 0
	r.mu.Unlock()
	if len(problems) == 0 || attempt == MaxSubmits {
		// The answer is in (or out of tries): end the run without another
		// model call to "summarise" the tool result.
		ctx.Actions().SkipSummarization = true
	}
	res := SubmitResult{Accepted: len(problems) == 0}
	for _, p := range problems {
		res.Problems = append(res.Problems, p.String())
	}
	return res
}

func toAny(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}
