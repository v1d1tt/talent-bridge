// Command coach-eval records the coach agent eval: it runs each candidate
// Gemini model on the fixed sessions, saves every model response as a
// cassette (internal/coach/testdata/eval/cassettes/<model>/), prints the
// table, and with -pick writes the winner to picked.txt. CI then replays
// the cassettes with no API key (go test ./internal/coach/).
//
//	GEMINI_API_KEY=... go run ./cmd/coach-eval -models gemini-3.8-flash,gemini-3.1-flash-lite -pick
//
// The pick rule (approved by the owner, 2026-11-30): the most grounded runs;
// within one session's worth of runs of the best, the lower median latency,
// then the lower cost. A preview model wins only if it beats every stable
// model on grounded runs.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/genai"

	"github.com/v1d1tt/talent-bridge/internal/coach"
)

// prices: paid tier, US dollars per million text tokens, Standard tier, read
// on aistudio.google.com/docs/pricing on 2026-11-29. The 3.8 and 3.6 Flash
// prices double on 2027-01-01.
var prices = map[string]coach.Price{
	"gemini-3.8-flash":       {Input: 0.75, Output: 3.75},
	"gemini-3.6-flash":       {Input: 0.75, Output: 3.75},
	"gemini-3.5-flash-lite":  {Input: 0.30, Output: 2.50},
	"gemini-3.1-flash-lite":  {Input: 0.25, Output: 1.50},
	"gemini-3-flash-preview": {Input: 0.50, Output: 3.00},
}

func main() {
	models := flag.String("models", "gemini-3.8-flash,gemini-3.6-flash,gemini-3.5-flash-lite,gemini-3.1-flash-lite,gemini-3-flash-preview", "comma-separated model IDs")
	dir := flag.String("dir", filepath.Join("internal", "coach", coach.EvalDir), "eval folder (sessions, drills.json is one level up)")
	repeat := flag.Int("repeat", 2, "runs per model and session (the first is saved as the cassette)")
	pause := flag.Duration("pause", 4*time.Second, "pause between runs (free-tier rate limits)")
	timeout := flag.Duration("timeout", 60*time.Second, "time limit per run (the server uses 25 s)")
	pick := flag.Bool("pick", false, "write the winner to picked.txt")
	flag.Parse()

	key := os.Getenv("GEMINI_API_KEY")
	if key == "" {
		log.Fatal("GEMINI_API_KEY is not set")
	}
	raw, err := os.ReadFile(filepath.Join(*dir, "..", "drills.json"))
	if err != nil {
		log.Fatal(err)
	}
	cat, err := coach.ParseCatalogue(raw)
	if err != nil {
		log.Fatal(err)
	}
	sessions, err := coach.LoadSessions(*dir)
	if err != nil {
		log.Fatal(err)
	}
	names := make([]string, 0, len(sessions))
	for n := range sessions {
		names = append(names, n)
	}
	slices.Sort(names)

	ctx := context.Background()
	var runs []coach.EvalRun
	for _, id := range strings.Split(*models, ",") {
		id = strings.TrimSpace(id)
		llm, err := gemini.NewModel(ctx, id, &genai.ClientConfig{APIKey: key, Backend: genai.BackendGeminiAPI})
		if err != nil {
			log.Fatal(err)
		}
		for _, name := range names {
			for i := range *repeat {
				rec := &coach.Recorder{LLM: llm}
				var recorded int64
				r, out, err := coach.EvalOne(ctx, name, sessions[name], rec, cat, *timeout, func() int64 {
					for _, c := range rec.Cassette().Calls {
						recorded += c.LatencyMS
					}
					return recorded
				})
				if err != nil {
					log.Fatal(err)
				}
				r.Model = id
				runs = append(runs, r)
				fmt.Printf("%-24s %-30s run %d: %-8s %-12s submits %d, %.1f s, %d tokens %v\n",
					id, name, i+1, r.Source, r.Reason, out.Submits, float64(r.LatencyMS)/1000,
					r.Usage.Input+r.Usage.Output+r.Usage.Thoughts, problems(r))
				if i == 0 && r.Reason != coach.ReasonModelError && r.Reason != coach.ReasonTimeout {
					if err := coach.SaveCassette(coach.CassettePath(*dir, id, name), rec.Cassette()); err != nil {
						log.Fatal(err)
					}
				}
				time.Sleep(*pause)
			}
		}
	}

	sums := coach.Summarize(runs, prices)
	fmt.Println()
	fmt.Print(coach.Table(sums))
	b, _ := json.MarshalIndent(runs, "", "  ")
	if err := os.WriteFile(filepath.Join(*dir, "results.json"), append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	if *pick {
		winner := pickModel(sums, *repeat)
		fmt.Println("\npicked:", winner)
		if err := os.WriteFile(filepath.Join(*dir, "picked.txt"), []byte(winner+"\n"), 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func problems(r coach.EvalRun) []string {
	var out []string
	for _, p := range r.Problems {
		out = append(out, p.String())
	}
	return out
}

func preview(id string) bool { return strings.Contains(id, "preview") }

// pickModel applies the owner's rule. slack is one session's worth of runs.
func pickModel(sums []coach.Summary, slack int) string {
	var stable []coach.Summary
	bestStable := -1
	for _, s := range sums {
		if !preview(s.Model) {
			stable = append(stable, s)
			bestStable = max(bestStable, s.Grounded)
		}
	}
	pool := stable
	for _, s := range sums {
		if preview(s.Model) && s.Grounded > bestStable {
			pool = []coach.Summary{s} // a preview only when it beats every stable model
		}
	}
	best := 0
	for _, s := range pool {
		best = max(best, s.Grounded)
	}
	var near []coach.Summary
	for _, s := range pool {
		if s.Grounded >= best-slack {
			near = append(near, s)
		}
	}
	slices.SortFunc(near, func(a, b coach.Summary) int {
		return cmp.Or(cmp.Compare(a.MedianMS, b.MedianMS), cmp.Compare(a.CostPerRunD, b.CostPerRunD))
	})
	return near[0].Model
}
