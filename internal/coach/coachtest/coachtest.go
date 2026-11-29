// Package coachtest has a fake model for tests outside the coach package:
// a well-behaved agent that runs the real ADK loop and tools and submits
// the template reply (or one a test changes).
package coachtest

import (
	"context"
	"encoding/json"
	"iter"
	"sync"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/v1d1tt/talent-bridge/internal/coach"
)

// Agent is a fake model.LLM. It asks for the faults and the history, then
// a plan for the top faults, then submits coach.ReplyFrom of what the tools
// returned, passed through Edit when set. Err makes every call fail.
type Agent struct {
	Edit func(coach.Reply) coach.Reply
	Err  error

	mu    sync.Mutex
	calls int
	// Shown is the user text of every request (what the model was shown).
	Shown []string
}

// Name is "coachtest".
func (a *Agent) Name() string { return "coachtest" }

// Calls is how many model calls were made.
func (a *Agent) Calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

// GenerateContent plays one step of the agent.
func (a *Agent) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		a.mu.Lock()
		a.calls++
		for _, c := range req.Contents {
			for _, p := range c.Parts {
				if c.Role == genai.RoleUser && p.Text != "" {
					a.Shown = append(a.Shown, p.Text)
				}
			}
		}
		a.mu.Unlock()
		if a.Err != nil {
			yield(nil, a.Err)
			return
		}
		results := map[string]map[string]any{}
		for _, c := range req.Contents {
			for _, p := range c.Parts {
				if fr := p.FunctionResponse; fr != nil {
					results[fr.Name] = fr.Response
				}
			}
		}
		var fc *genai.FunctionCall
		switch {
		case results[coach.ToolSubmit] != nil:
			yield(&model.LLMResponse{Content: genai.NewContentFromText("done", genai.RoleModel)}, nil)
			return
		case results[coach.ToolBuildDrillPlan] != nil:
			var faults coach.FaultsResult
			var plan coach.Plan
			convert(results[coach.ToolGetFaults], &faults)
			convert(results[coach.ToolBuildDrillPlan], &plan)
			reply := coach.ReplyFrom(faults, plan)
			if a.Edit != nil {
				reply = a.Edit(reply)
			}
			var args map[string]any
			convert(reply, &args)
			fc = &genai.FunctionCall{Name: coach.ToolSubmit, Args: args}
		case results[coach.ToolGetFaults] != nil:
			var faults coach.FaultsResult
			convert(results[coach.ToolGetFaults], &faults)
			focus := []string{}
			for _, f := range faults.Faults[:min(len(faults.Faults), coach.MaxFocus)] {
				focus = append(focus, f.Code)
			}
			fc = &genai.FunctionCall{Name: coach.ToolBuildDrillPlan, Args: map[string]any{"focus": focus}}
		default:
			yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{
				{FunctionCall: &genai.FunctionCall{Name: coach.ToolGetFaults, Args: map[string]any{}}},
				{FunctionCall: &genai.FunctionCall{Name: coach.ToolGetHistory, Args: map[string]any{}}},
			}}}, nil)
			return
		}
		yield(&model.LLMResponse{Content: &genai.Content{Role: genai.RoleModel, Parts: []*genai.Part{{FunctionCall: fc}}}}, nil)
	}
}

func convert(from, to any) {
	b, _ := json.Marshal(from)
	_ = json.Unmarshal(b, to)
}
