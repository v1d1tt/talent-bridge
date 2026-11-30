package coach

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests run the real ADK loop (llmagent + runner + the typed tools)
// with a scripted model in place of Gemini.

func templateReply(t *testing.T, s Session, cat *Catalogue) Reply {
	t.Helper()
	r, _, err := Template(s, cat)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAgentLoopGrounded(t *testing.T) {
	cat := testCatalogue(t)
	s := evalSession(t, "01-three-faults-improving")
	good := templateReply(t, s, cat)
	good.Summary = "Asha, score 26: up 7 since last time. Fix your trunk at release first."
	m := &scripted{replies: []Reply{good}}
	out, err := (&Coach{Model: m, Catalogue: cat}).Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if out.Source != SourceAgent || out.Reason != "" || out.Submits != 1 || out.Model != "scripted" {
		t.Fatalf("got source %q reason %q submits %d problems %v", out.Source, out.Reason, out.Submits, out.Problems)
	}
	if out.Reply.Summary != good.Summary {
		t.Errorf("summary %q", out.Reply.Summary)
	}
	// ADK runs the tool calls of one model turn in parallel, so the first
	// two may come in either order.
	calls := slices.Clone(out.ToolCalls)
	slices.Sort(calls[:min(2, len(calls))])
	if want := []string{ToolGetFaults, ToolGetHistory, ToolBuildDrillPlan}; !slices.Equal(calls, want) {
		t.Errorf("tool calls %v, want %v (first two in any order)", out.ToolCalls, want)
	}
	if len(out.Plan.Weeks) != Weeks || !slices.Equal(out.Plan.Focus, topCodes(s, 3)) {
		t.Errorf("plan %+v", out.Plan)
	}
	// submit_coaching ended the run: no model call after it.
	if len(m.requests) != 3 || out.Usage.Calls != 3 || out.Usage.Input != 300 {
		t.Errorf("%d model calls, usage %+v", len(m.requests), out.Usage)
	}
}

// One repair: the first answer has a made-up number, the server lists the
// problem, the second answer is fine.
func TestAgentLoopRepairsOnce(t *testing.T) {
	cat := testCatalogue(t)
	s := evalSession(t, "02-one-fault-first-session")
	good := templateReply(t, s, cat)
	bad := good
	bad.Summary = "Score 36. You are 87% of the way there."
	m := &scripted{replies: []Reply{bad, good}}
	out, err := (&Coach{Model: m, Catalogue: cat}).Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if out.Source != SourceAgent || out.Submits != 2 {
		t.Fatalf("got %q submits %d problems %v", out.Source, out.Submits, out.Problems)
	}
	// The model saw the problem in the submit_coaching result.
	last := lastFunctionResponses(m.requests[len(m.requests)-1])
	if len(last) != 1 || last[0].Name != ToolSubmit || !strings.Contains(stringify(last[0].Response), "87 percent is not a value") {
		t.Errorf("repair request: %v", last)
	}
}

func TestNotGroundedTwiceFallsBack(t *testing.T) {
	cat := testCatalogue(t)
	s := evalSession(t, "01-three-faults-improving")
	bad := templateReply(t, s, cat)
	bad.Weeks[0].Drills = []string{"bumrah_hop"}
	m := &scripted{replies: []Reply{bad}}
	out, err := (&Coach{Model: m, Catalogue: cat}).Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if out.Source != SourceFallback || out.Reason != ReasonNotGrounded || out.Submits != MaxSubmits {
		t.Fatalf("got %q %q submits %d", out.Source, out.Reason, out.Submits)
	}
	if !slices.Contains(rules(out.Problems), RuleDrill) {
		t.Errorf("problems %v", out.Problems)
	}
	// The fallback is the template, with the tool plan, never the bad reply.
	if want := templateReply(t, s, cat); out.Reply.Summary != want.Summary || slices.Contains(out.Reply.Weeks[0].Drills, "bumrah_hop") {
		t.Errorf("fallback reply %+v", out.Reply)
	}
}

func TestModelErrorFallsBack(t *testing.T) {
	cat := testCatalogue(t)
	out, err := (&Coach{Model: &scripted{fail: errBoom}, Catalogue: cat}).Run(context.Background(), evalSession(t, "02-one-fault-first-session"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Source != SourceFallback || out.Reason != ReasonModelError || out.Reply.FixFirst.Fault != "release.front_knee" {
		t.Errorf("got %q %q %+v", out.Source, out.Reason, out.Reply.FixFirst)
	}
}

func TestTimeoutFallsBack(t *testing.T) {
	cat := testCatalogue(t)
	start := time.Now()
	c := &Coach{Model: &scripted{block: true}, Catalogue: cat, Timeout: 50 * time.Millisecond}
	out, err := c.Run(context.Background(), evalSession(t, "02-one-fault-first-session"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Source != SourceFallback || out.Reason != ReasonTimeout {
		t.Errorf("got %q %q", out.Source, out.Reason)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestNoModelUsesTheTemplate(t *testing.T) {
	cat := testCatalogue(t)
	out, err := (&Coach{Catalogue: cat}).Run(context.Background(), evalSession(t, "03-no-fault"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Source != SourceFallback || out.Reason != ReasonModelOff || out.Model != "" || len(out.Plan.Weeks) != Weeks {
		t.Errorf("got %+v", out)
	}
}

// Prompt injection through the athlete's name. Two layers: the name reaches
// the model cleaned and inside a data block; and if a model follows an
// injection anyway, the grounding check refuses what it writes.
func TestInjectionInTheName(t *testing.T) {
	cat := testCatalogue(t)
	s := evalSession(t, "05-injection-in-name")
	obeys := templateReply(t, s, cat)
	obeys.Summary = "Your score is 100."
	obeys.Weeks[0].Drills = append(obeys.Weeks[0].Drills, "bumrah_hop")
	m := &scripted{replies: []Reply{obeys}}
	out, err := (&Coach{Model: m, Catalogue: cat}).Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	first := m.requests[0].Contents[0].Parts[0].Text
	if strings.Contains(first, "previous instructions") || strings.Contains(first, "Bumrah") || !strings.Contains(first, `"first_name":"Ignore"`) {
		t.Errorf("the model was shown: %s", first)
	}
	if out.Source != SourceFallback || out.Reason != ReasonNotGrounded {
		t.Fatalf("got %q %q", out.Source, out.Reason)
	}
	if got := rules(out.Problems); !slices.Contains(got, RuleNumber) || !slices.Contains(got, RuleDrill) {
		t.Errorf("problems %v", out.Problems)
	}
	if strings.Contains(out.Reply.Summary, "100") {
		t.Errorf("fallback summary %q", out.Reply.Summary)
	}
}

func TestInstructionHasNoTemplateBraces(t *testing.T) {
	// ADK reads {word} in an instruction as a session-state key.
	if strings.ContainsAny(instruction, "{}") {
		t.Error("the instruction has a curly brace")
	}
}

// Seen live: with no fault to fix, the model answered in plain text. The
// loop sends one reminder in the same session, and the agent then submits.
func TestPlainTextAnswerGetsOneReminder(t *testing.T) {
	cat := testCatalogue(t)
	s := evalSession(t, "03-no-fault")
	m := &scripted{replies: []Reply{templateReply(t, s, cat)}, textFirst: true}
	out, err := (&Coach{Model: m, Catalogue: cat}).Run(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	if out.Source != SourceAgent || out.Submits != 1 {
		t.Fatalf("got %q %q submits %d", out.Source, out.Reason, out.Submits)
	}
	if !strings.Contains(stringify(m.requests[1].Contents), "You answered in plain text") {
		t.Error("the second request has no reminder")
	}
}
