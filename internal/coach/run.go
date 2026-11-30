package coach

import (
	"slices"
	"time"
)

// The coach note of one analysis is a small state machine
// (docs/state-machines.md, machine 2). It is stored in analyses.coaching,
// coach_attempts and coach_started_at; RunStateOf reads it back, and Decide
// says what a request for the note does in each state.
//
//	none ──claim──▶ running ──stored──▶ agent (final)
//	                   │          └────▶ fallback: retryable ──claim──▶ running
//	                   │                          └ final (not grounded, or no runs left)
//	                   └── lease ends (the run died) ──▶ back to what is stored
//
// The atomic step is the SQL of ClaimCoachRun: it claims a run in exactly
// the states where Decide answers Run (a database test checks the two
// agree), so two requests at once can never both run the model.

// RunLease is how long a claimed run blocks a second run. It is longer than
// the coach's own time limit (DefaultTimeout) plus the database writes, and
// short enough that a run lost with its replica frees the note soon.
const RunLease = 60 * time.Second

// RunState is where an analysis's coach note stands.
type RunState string

// The states of a coach note.
const (
	RunNone      RunState = "none"      // no note, no run going
	RunRunning   RunState = "running"   // a claimed run has not stored its note yet
	RunAgent     RunState = "agent"     // the agent's note: final
	RunRetryable RunState = "retryable" // a fallback after a model error, a timeout or a model that was off
	RunFinal     RunState = "final"     // a fallback that stays: not grounded, or a reason with no retry
)

// RunFacts is what the database says about one analysis's note.
type RunFacts struct {
	Source   string // "" (no note), SourceAgent or SourceFallback
	Reason   string // the fallback's reason
	Attempts int    // model runs used (coach_attempts)
	Running  bool   // coach_started_at is inside RunLease
}

// RunStateOf names the state of the facts. retry lists the fallback reasons
// a new run may replace (Service.retryReasons: none when the model is off).
func RunStateOf(f RunFacts, retry []string) RunState {
	switch {
	case f.Source == SourceAgent:
		return RunAgent
	case f.Running:
		return RunRunning
	case f.Source == "":
		return RunNone
	case f.Source == SourceFallback && slices.Contains(retry, f.Reason):
		return RunRetryable
	default:
		return RunFinal
	}
}

// Step is what a request for the note does.
type Step string

// The three steps.
const (
	StepRun   Step = "run"   // claim a run and call the model
	StepWait  Step = "wait"  // another request's run is going: wait for its note
	StepServe Step = "serve" // answer with what is stored (429 when there is nothing)
)

// Decide returns the step for a state, with `attempts` runs used of `max`.
func Decide(s RunState, attempts, max int) Step {
	switch s {
	case RunRunning:
		return StepWait
	case RunNone, RunRetryable:
		if attempts < max {
			return StepRun
		}
	}
	return StepServe
}
