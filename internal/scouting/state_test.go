package scouting

import (
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/store"
)

// TestTransitionTable checks every (state, action) pair: only a pending
// request changes, and each action has one end state and one side.
func TestTransitionTable(t *testing.T) {
	const (
		pending   = store.ContactRequestStatePending
		accepted  = store.ContactRequestStateAccepted
		declined  = store.ContactRequestStateDeclined
		withdrawn = store.ContactRequestStateWithdrawn
	)
	type want struct {
		to store.ContactRequestState
		ok bool
	}
	table := map[store.ContactRequestState]map[Action]want{
		pending:   {Accept: {accepted, true}, Decline: {declined, true}, Withdraw: {withdrawn, true}},
		accepted:  {Accept: {}, Decline: {}, Withdraw: {}},
		declined:  {Accept: {}, Decline: {}, Withdraw: {}},
		withdrawn: {Accept: {}, Decline: {}, Withdraw: {}},
	}
	for from, row := range table {
		for act, w := range row {
			to, ok := Next(from, act)
			if ok != w.ok || (ok && to != w.to) {
				t.Errorf("Next(%s, %s) = %s, %v; want %s, %v", from, act, to, ok, w.to, w.ok)
			}
		}
	}
	// Unknown states and actions never move.
	if _, ok := Next("archived", Accept); ok {
		t.Error("an unknown state moved")
	}
	if _, ok := Next(pending, "approve"); ok {
		t.Error("an unknown action moved")
	}
	for act, side := range map[Action]Side{Accept: AthleteSide, Decline: AthleteSide, Withdraw: CoachSide} {
		if act.Side() != side {
			t.Errorf("%s.Side() = %s, want %s", act, act.Side(), side)
		}
	}
}
