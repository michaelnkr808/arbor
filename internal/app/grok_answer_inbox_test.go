package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheInboxOffersAForAGrokApprovalOnly(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	for name, inPane := range map[string]bool{
		"approval-command-captured-130x42": false,
		"approval-edit-captured-130x42":    false,
		"approval-command-captured-45x24":  true,
		"trust-question":                   true,
	} {
		e, session := askScene(t, k, gkScreen(t, name))
		if got := e.m.inboxAnsweredInPane(inboxview.Item{RowKey: k.RowKey(session)}); got != inPane {
			t.Errorf("%s: answered in its pane %v, want %v", name, got, inPane)
		}
	}
}
