package coach

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"google.golang.org/adk/v2/model"
)

// The eval harness (GLOSSARY: eval harness). It runs the coach agent on the
// fixed sessions in testdata/eval/sessions and scores each run:
//
//   - grounded: the agent's own reply passed the grounding check (the
//     source is "agent", not the template fallback);
//   - first try: it passed on the first submit, with no repair;
//   - latency: model time, from the recording;
//   - tokens and cost: from the model's usage metadata and the price list.
//
// Two modes. Record (cmd/coach-eval, needs GEMINI_API_KEY): run the live
// model and save every model response as a cassette. Replay (go test, in
// CI, no key): answer from the cassettes, and run everything else for real:
// the ADK loop, the tools, the grounding check. A replay whose requests no
// longer match the recording fails as stale, so a prompt or tool change
// cannot pass on an old recording.

// EvalRun is one session's result.
type EvalRun struct {
	Session   string    `json:"session"`
	Model     string    `json:"model"`
	Source    string    `json:"source"`
	Reason    string    `json:"reason,omitempty"`
	Grounded  bool      `json:"grounded"`
	FirstTry  bool      `json:"first_try"`
	Problems  []Problem `json:"problems,omitempty"`
	LatencyMS int64     `json:"latency_ms"`
	Usage     Usage     `json:"usage"`
}

// EvalDir is where the eval files live, relative to this package.
const EvalDir = "testdata/eval"

// LoadSessions reads the fixed sessions, by file name without ".json".
func LoadSessions(dir string) (map[string]Session, error) {
	files, err := filepath.Glob(filepath.Join(dir, "sessions", "*.json"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("coach: no sessions in %s", dir)
	}
	out := map[string]Session{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var s Session
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out[strings.TrimSuffix(filepath.Base(f), ".json")] = s
	}
	return out, nil
}

// CassettePath is where a model's recording of a session lives.
func CassettePath(dir, modelID, sessionName string) string {
	return filepath.Join(dir, "cassettes", modelID, sessionName+".json")
}

// LoadCassette reads a cassette.
func LoadCassette(path string) (Cassette, error) {
	var c Cassette
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

// SaveCassette writes a cassette.
func SaveCassette(path string, c Cassette) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// EvalOne runs the coach once with the given model and scores the run.
// recordedMS, when > 0, is the model time from a recording (a replay takes
// no time of its own).
func EvalOne(ctx context.Context, name string, s Session, m model.LLM, cat *Catalogue, timeout time.Duration, recordedMS func() int64) (EvalRun, Coaching, error) {
	start := time.Now()
	out, err := (&Coach{Model: m, Catalogue: cat, Timeout: timeout}).Run(ctx, s)
	if err != nil {
		return EvalRun{}, out, err
	}
	r := EvalRun{Session: name, Model: m.Name(), Source: out.Source, Reason: out.Reason,
		Grounded: out.Source == SourceAgent, Problems: out.Problems, Usage: out.Usage,
		LatencyMS: time.Since(start).Milliseconds()}
	r.FirstTry = r.Grounded && out.Submits == 1
	if recordedMS != nil {
		r.LatencyMS = recordedMS()
	}
	return r, out, nil
}

// Price is a model's paid price in US dollars per million tokens. Thinking
// tokens are billed as output.
type Price struct{ Input, Output float64 }

// Cost of one run in US dollars.
func (p Price) Cost(u Usage) float64 {
	return (float64(u.Input)*p.Input + float64(u.Output+u.Thoughts)*p.Output) / 1e6
}

// Prices: paid tier, US dollars per million text tokens, Standard tier, read
// on aistudio.google.com/docs/pricing on 2026-11-29. The 3.8 and 3.6 Flash
// prices double on 2027-01-01.
var Prices = map[string]Price{
	"gemini-3.8-flash":       {Input: 0.75, Output: 3.75},
	"gemini-3.6-flash":       {Input: 0.75, Output: 3.75},
	"gemini-3.5-flash-lite":  {Input: 0.30, Output: 2.50},
	"gemini-3.1-flash-lite":  {Input: 0.25, Output: 1.50},
	"gemini-3-flash-preview": {Input: 0.50, Output: 3.00},
}

// Summary is one model's line in the eval table.
type Summary struct {
	Model       string
	Runs        int
	Grounded    int
	FirstTry    int
	MedianMS    int64
	MeanTokens  int
	CostPerRunD float64 // US dollars
}

// Summarize groups runs by model.
func Summarize(runs []EvalRun, prices map[string]Price) []Summary {
	by := map[string][]EvalRun{}
	for _, r := range runs {
		by[r.Model] = append(by[r.Model], r)
	}
	var out []Summary
	for m, rs := range by {
		s := Summary{Model: m, Runs: len(rs)}
		var lat []int64
		var tokens int
		var cost float64
		for _, r := range rs {
			if r.Grounded {
				s.Grounded++
			}
			if r.FirstTry {
				s.FirstTry++
			}
			lat = append(lat, r.LatencyMS)
			tokens += r.Usage.Input + r.Usage.Output + r.Usage.Thoughts
			cost += prices[m].Cost(r.Usage)
		}
		slices.Sort(lat)
		s.MedianMS = lat[len(lat)/2]
		s.MeanTokens = tokens / len(rs)
		s.CostPerRunD = cost / float64(len(rs))
		out = append(out, s)
	}
	// The pick rule (approved by the owner, 2026-11-30): most grounded runs,
	// then the lower median latency, then the lower cost.
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Grounded != b.Grounded {
			return a.Grounded > b.Grounded
		}
		if a.MedianMS != b.MedianMS {
			return a.MedianMS < b.MedianMS
		}
		return a.CostPerRunD < b.CostPerRunD
	})
	return out
}

// Table prints the summaries as a Markdown table.
func Table(sums []Summary) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 1, ' ', 0)
	_, _ = fmt.Fprintln(w, "| Model\t| Grounded\t| First try\t| Median latency\t| Tokens per run\t| Cost per run\t|")
	_, _ = fmt.Fprintln(w, "|---\t|---\t|---\t|---\t|---\t|---\t|")
	for _, s := range sums {
		_, _ = fmt.Fprintf(w, "| %s\t| %d/%d\t| %d/%d\t| %.1f s\t| %d\t| $%.4f\t|\n",
			s.Model, s.Grounded, s.Runs, s.FirstTry, s.Runs, float64(s.MedianMS)/1000, s.MeanTokens, s.CostPerRunD)
	}
	_ = w.Flush()
	return b.String()
}
