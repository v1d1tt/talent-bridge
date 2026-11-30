package scouting

import "github.com/v1d1tt/talent-bridge/internal/store"

// Action is a change to a contact request.
type Action string

// The three actions. Each one belongs to one side of the request.
const (
	Accept   Action = "accept"   // the athlete
	Decline  Action = "decline"  // the athlete
	Withdraw Action = "withdraw" // the coach
)

// Side is who may take an action: the request's athlete or its coach.
type Side string

// The two sides of a request.
const (
	AthleteSide Side = "athlete"
	CoachSide   Side = "coach"
)

// Side says who may take the action.
func (a Action) Side() Side {
	if a == Withdraw {
		return CoachSide
	}
	return AthleteSide
}

// transitions is the whole state machine (GLOSSARY "Contact request"):
// only a pending request changes, once, to an end state.
var transitions = map[store.ContactRequestState]map[Action]store.ContactRequestState{
	store.ContactRequestStatePending: {
		Accept:   store.ContactRequestStateAccepted,
		Decline:  store.ContactRequestStateDeclined,
		Withdraw: store.ContactRequestStateWithdrawn,
	},
}

// Next returns the state after the action, and false when the action is
// not allowed from that state. The database has the same rule twice: every
// update matches state = 'pending' only, and a trigger refuses any other
// change (migration 00009).
func Next(from store.ContactRequestState, act Action) (store.ContactRequestState, bool) {
	to, ok := transitions[from][act]
	return to, ok
}
