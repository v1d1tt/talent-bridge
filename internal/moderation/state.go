package moderation

import "github.com/v1d1tt/talent-bridge/internal/store"

// transitions is the whole report state machine (GLOSSARY "Report"): only
// an open report changes, once. A dismiss closes this report; a hide or a
// ban actions it (and the subject's other open reports). The database has
// the same rule twice: every update matches state = 'open' only, and the
// reports_guard trigger refuses any other change (migration 00012).
var transitions = map[store.ReportState]map[store.ModerationAction]store.ReportState{
	store.ReportStateOpen: {
		store.ModerationActionDismiss: store.ReportStateDismissed,
		store.ModerationActionHide:    store.ReportStateActioned,
		store.ModerationActionBan:     store.ReportStateActioned,
	},
}

// Next returns the report's state after the admin's action, and false when
// the action does not change a report in that state (unhide and unban act
// on users, not reports).
func Next(from store.ReportState, act store.ModerationAction) (store.ReportState, bool) {
	to, ok := transitions[from][act]
	return to, ok
}
