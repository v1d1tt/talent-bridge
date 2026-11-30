package coach

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

func testCatalogue(t testing.TB) *Catalogue {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "drills.json"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseCatalogue(b)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// evalSessions reads the fixed eval sessions, by name.
func evalSessions(t testing.TB) map[string]Session {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "eval", "sessions", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no eval sessions: %v", err)
	}
	out := map[string]Session{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var s Session
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		out[strings.TrimSuffix(filepath.Base(f), ".json")] = s
	}
	return out
}

func evalSession(t testing.TB, name string) Session {
	t.Helper()
	s, ok := evalSessions(t)[name]
	if !ok {
		t.Fatalf("no session %q", name)
	}
	return s
}

// toolCalls are the calls a well-behaved run makes, computed directly.
func toolCalls(t testing.TB, s Session, cat *Catalogue, focus []string) []call {
	t.Helper()
	plan, err := DrillPlan(s, cat, PlanArgs{Focus: focus})
	if err != nil {
		t.Fatal(err)
	}
	return []call{
		{ToolGetFaults, Faults(s)},
		{ToolGetHistory, History(s, HistoryArgs{})},
		{ToolBuildDrillPlan, plan},
	}
}

func topCodes(s Session, n int) []string {
	var out []string
	for i, f := range Faults(s).Faults {
		if i == n {
			break
		}
		out = append(out, f.Code)
	}
	return out
}

// scripted is a fake model.LLM that plays a well-behaved agent: it asks for
// the facts, then the plan, then submits replies[0], and after a refusal
// replies[1], and so on. It runs the real ADK loop and the real tools.
type scripted struct {
	replies []Reply
	// fail makes every call return this error.
	fail error
	// block makes every call wait until the context ends (a timeout).
	block bool
	// textFirst makes the first call answer in plain text (seen live).
	textFirst bool

	mu       sync.Mutex
	requests []*model.LLMRequest
	submits  int
}

func (m *scripted) Name() string { return "scripted" }

func (m *scripted) GenerateContent(ctx context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		m.mu.Lock()
		m.requests = append(m.requests, req)
		m.mu.Unlock()
		if m.block {
			<-ctx.Done()
			yield(nil, ctx.Err())
			return
		}
		if m.fail != nil {
			yield(nil, m.fail)
			return
		}
		m.mu.Lock()
		text := m.textFirst && len(m.requests) == 1
		m.mu.Unlock()
		if text {
			yield(&model.LLMResponse{Content: genai.NewContentFromText("Score 57. No faults. Keep going.", genai.RoleModel)}, nil)
			return
		}
		last := lastFunctionResponses(req)
		var calls []*genai.FunctionCall
		switch {
		case len(last) == 0:
			calls = []*genai.FunctionCall{{Name: ToolGetFaults, Args: map[string]any{}}, {Name: ToolGetHistory, Args: map[string]any{"limit": 3}}}
		case last[0].Name == ToolGetFaults || last[0].Name == ToolGetHistory:
			var focus []any
			for _, r := range last {
				if r.Name != ToolGetFaults {
					continue
				}
				fs, _ := r.Response["faults"].([]any)
				for i, f := range fs {
					if i < MaxFocus {
						focus = append(focus, f.(map[string]any)["code"])
					}
				}
			}
			calls = []*genai.FunctionCall{{Name: ToolBuildDrillPlan, Args: map[string]any{"focus": focus}}}
		case last[0].Name == ToolBuildDrillPlan || last[0].Name == ToolSubmit:
			m.mu.Lock()
			i := min(m.submits, len(m.replies)-1)
			m.submits++
			m.mu.Unlock()
			calls = []*genai.FunctionCall{{Name: ToolSubmit, Args: replyArgs(m.replies[i])}}
		default:
			yield(&model.LLMResponse{Content: genai.NewContentFromText("done", genai.RoleModel)}, nil)
			return
		}
		parts := make([]*genai.Part, len(calls))
		for i, c := range calls {
			parts[i] = &genai.Part{FunctionCall: c}
		}
		yield(&model.LLMResponse{
			Content:       &genai.Content{Role: genai.RoleModel, Parts: parts},
			UsageMetadata: &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 100, CandidatesTokenCount: 20},
		}, nil)
	}
}

func lastFunctionResponses(req *model.LLMRequest) []*genai.FunctionResponse {
	for _, c := range slices.Backward(req.Contents) {
		var out []*genai.FunctionResponse
		for _, p := range c.Parts {
			if p.FunctionResponse != nil {
				out = append(out, p.FunctionResponse)
			}
		}
		if len(out) > 0 {
			return out
		}
		if c.Role == genai.RoleModel {
			continue
		}
		return nil
	}
	return nil
}

func replyArgs(r Reply) map[string]any {
	b, _ := json.Marshal(r)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

var errBoom = errors.New("boom")

func stringify(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
