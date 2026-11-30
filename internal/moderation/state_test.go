package moderation

import (
	"testing"

	"github.com/v1d1tt/talent-bridge/internal/store"
)

// TestReportTransitionTable checks every (state, action) pair: only an open
// report changes, once; dismiss closes it as dismissed, hide and ban as
// actioned; unhide and unban never change a report.
func TestReportTransitionTable(t *testing.T) {
	const (
		open      = store.ReportStateOpen
		actioned  = store.ReportStateActioned
		dismissed = store.ReportStateDismissed
	)
	type want struct {
		to store.ReportState
		ok bool
	}
	all := []store.ModerationAction{
		store.ModerationActionDismiss, store.ModerationActionHide, store.ModerationActionBan,
		store.ModerationActionUnhide, store.ModerationActionUnban,
	}
	table := map[store.ReportState]map[store.ModerationAction]want{
		open: {
			store.ModerationActionDismiss: {dismissed, true},
			store.ModerationActionHide:    {actioned, true},
			store.ModerationActionBan:     {actioned, true},
		},
		actioned:  {},
		dismissed: {},
	}
	for from, row := range table {
		for _, act := range all {
			w := row[act]
			to, ok := Next(from, act)
			if ok != w.ok || (ok && to != w.to) {
				t.Errorf("Next(%s, %s) = %s, %v; want %s, %v", from, act, to, ok, w.to, w.ok)
			}
		}
	}
	if _, ok := Next("archived", store.ModerationActionDismiss); ok {
		t.Error("an unknown state moved")
	}
	if _, ok := Next(open, "approve"); ok {
		t.Error("an unknown action moved")
	}
}
