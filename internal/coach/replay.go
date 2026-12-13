package coach

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/adk/v2/model"
	"google.golang.org/genai"
)

// A cassette is a recorded run: every model response, in order. The eval
// harness replays cassettes in CI (recorded-response mode), so CI needs no
// API key, and still runs the real agent loop: ADK, the real tools on the
// session, the grounding check. Only the model's answers come from the
// file.
type Cassette struct {
	Model string         `json:"model"`
	Calls []RecordedCall `json:"calls"`
}

// RecordedCall is one model call.
type RecordedCall struct {
	// RequestHash is a hash of what the model was shown: the system
	// instruction, the tool declarations, the user turn and every tool
	// result. A replay whose request differs means the cassette is stale
	// (the prompt, a tool or the session changed): record it again.
	RequestHash string             `json:"request_hash"`
	LatencyMS   int64              `json:"latency_ms"`
	Response    *model.LLMResponse `json:"response"`
}

// RequestHash hashes the parts of a request that decide the model's answer.
// The model's own earlier turns are left out (they come from the cassette),
// and so are function call IDs (ADK may make them up).
func RequestHash(req *model.LLMRequest) string {
	type part struct {
		Role, Text, Fn string
		Result         map[string]any `json:",omitempty"`
	}
	var parts []part
	if cfg := req.Config; cfg != nil {
		if si := cfg.SystemInstruction; si != nil {
			for _, p := range si.Parts {
				parts = append(parts, part{Role: "system", Text: p.Text})
			}
		}
		for _, t := range cfg.Tools {
			for _, fd := range t.FunctionDeclarations {
				b, _ := json.Marshal(fd)
				parts = append(parts, part{Role: "tool", Text: string(b)})
			}
		}
	}
	for _, c := range req.Contents {
		if c == nil || c.Role == "model" {
			continue
		}
		var turn []part
		for _, p := range c.Parts {
			switch {
			case p.FunctionResponse != nil:
				turn = append(turn, part{Role: c.Role, Fn: p.FunctionResponse.Name, Result: p.FunctionResponse.Response})
			case p.Text != "":
				turn = append(turn, part{Role: c.Role, Text: p.Text})
			}
		}
		// ADK runs one turn's tool calls in parallel, so their results may
		// come in either order: sort them by tool name.
		slices.SortStableFunc(turn, func(a, b part) int { return strings.Compare(a.Fn, b.Fn) })
		parts = append(parts, turn...)
	}
	b, _ := json.Marshal(parts)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// Replay is a model.LLM that answers from a cassette.
type Replay struct {
	c  Cassette
	mu sync.Mutex
	i  int
	// SkipHash turns off the stale check, and EndWhenEmpty answers "end"
	// when the calls run out: both for tests that plant a changed answer on
	// purpose, so the run goes on past the recording.
	SkipHash     bool
	EndWhenEmpty bool
}

// NewReplay returns a replay of the cassette.
func NewReplay(c Cassette) *Replay { return &Replay{c: c} }

// Name is the recorded model's name.
func (r *Replay) Name() string { return r.c.Model }

// Capabilities: the coach agent sets no output schema, so none are needed.
func (r *Replay) Capabilities() model.Capabilities { return model.Capabilities{} }

// GenerateContent returns the next recorded response.
func (r *Replay) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		r.mu.Lock()
		i := r.i
		r.i++
		r.mu.Unlock()
		if i >= len(r.c.Calls) && r.EndWhenEmpty {
			yield(&model.LLMResponse{Content: genai.NewContentFromText("end", genai.RoleModel)}, nil)
			return
		}
		if i >= len(r.c.Calls) {
			yield(nil, fmt.Errorf("replay: the cassette has %d calls; call %d was asked for", len(r.c.Calls), i+1))
			return
		}
		rc := r.c.Calls[i]
		if h := RequestHash(req); !r.SkipHash && h != rc.RequestHash {
			yield(nil, fmt.Errorf("replay: call %d: request hash %s, recorded %s: the cassette is stale, record it again", i+1, h, rc.RequestHash))
			return
		}
		yield(rc.Response, nil)
	}
}

// RecordedMS is the model time of the whole recording.
func (r *Replay) RecordedMS() int64 {
	var ms int64
	for _, c := range r.c.Calls {
		ms += c.LatencyMS
	}
	return ms
}

// Recorder wraps a real model and records every call into a cassette.
type Recorder struct {
	LLM model.LLM
	mu  sync.Mutex
	c   Cassette
}

// Name is the wrapped model's name.
func (r *Recorder) Name() string { return r.LLM.Name() }

// Capabilities are the wrapped model's.
func (r *Recorder) Capabilities() model.Capabilities { return r.LLM.Capabilities() }

// GenerateContent calls the real model (never streaming) and records the
// final response.
func (r *Recorder) GenerateContent(ctx context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		hash, start := RequestHash(req), time.Now()
		var last *model.LLMResponse
		for resp, err := range r.LLM.GenerateContent(ctx, req, false) {
			if err != nil {
				yield(nil, err)
				return
			}
			last = resp
		}
		r.mu.Lock()
		r.c.Model = r.LLM.Name()
		r.c.Calls = append(r.c.Calls, RecordedCall{RequestHash: hash, LatencyMS: time.Since(start).Milliseconds(), Response: last})
		r.mu.Unlock()
		yield(last, nil)
	}
}

// Cassette returns what was recorded so far.
func (r *Recorder) Cassette() Cassette {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.c
	c.Calls = append([]RecordedCall(nil), r.c.Calls...)
	return c
}
