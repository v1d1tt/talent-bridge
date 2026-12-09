package coach

import "testing"

func TestRunStateOf(t *testing.T) {
	retry := []string{ReasonModelError, ReasonTimeout, ReasonModelOff, ReasonDailyCap}
	for _, c := range []struct {
		name  string
		facts RunFacts
		retry []string
		want  RunState
	}{
		{"nothing stored", RunFacts{}, retry, RunNone},
		{"a run holds the lease", RunFacts{Attempts: 1, Running: true}, retry, RunRunning},
		{"a retry holds the lease over a fallback", RunFacts{Source: SourceFallback, Reason: ReasonTimeout, Attempts: 2, Running: true}, retry, RunRunning},
		{"the agent's note, even with a late lease", RunFacts{Source: SourceAgent, Attempts: 2, Running: true}, retry, RunAgent},
		{"the agent's note", RunFacts{Source: SourceAgent, Attempts: 1}, retry, RunAgent},
		{"fallback after a model error", RunFacts{Source: SourceFallback, Reason: ReasonModelError, Attempts: 1}, retry, RunRetryable},
		{"fallback after a timeout", RunFacts{Source: SourceFallback, Reason: ReasonTimeout, Attempts: 1}, retry, RunRetryable},
		{"fallback after the daily cap", RunFacts{Source: SourceFallback, Reason: ReasonDailyCap, Attempts: 1}, retry, RunRetryable},
		{"fallback: not grounded", RunFacts{Source: SourceFallback, Reason: ReasonNotGrounded, Attempts: 1}, retry, RunFinal},
		{"fallback: the model is off for good", RunFacts{Source: SourceFallback, Reason: ReasonModelOff, Attempts: 1}, []string{}, RunFinal},
	} {
		if got := RunStateOf(c.facts, c.retry); got != c.want {
			t.Errorf("%s: RunStateOf = %s, want %s", c.name, got, c.want)
		}
	}
}

// TestDecideTable checks every state with runs left and with none: only
// none and retryable may run the model; running waits; the rest serve.
func TestDecideTable(t *testing.T) {
	want := map[RunState][2]Step{ // [runs left, no runs left]
		RunNone:      {StepRun, StepServe},
		RunRunning:   {StepWait, StepWait},
		RunAgent:     {StepServe, StepServe},
		RunRetryable: {StepRun, StepServe},
		RunFinal:     {StepServe, StepServe},
	}
	for s, steps := range want {
		if got := Decide(s, MaxRuns-1, MaxRuns); got != steps[0] {
			t.Errorf("Decide(%s, runs left) = %s, want %s", s, got, steps[0])
		}
		if got := Decide(s, MaxRuns, MaxRuns); got != steps[1] {
			t.Errorf("Decide(%s, no runs left) = %s, want %s", s, got, steps[1])
		}
	}
	if got := Decide("archived", 0, MaxRuns); got != StepServe {
		t.Errorf("an unknown state = %s, want serve", got)
	}
}
