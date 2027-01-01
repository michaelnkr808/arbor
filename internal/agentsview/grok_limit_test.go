package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestAGrokRowAtItsUsageLimitCardSaysTheLimit(t *testing.T) {
	screen := grokRealScreen(t, "usage-limit-card-80x24")
	program := programs.ByID(programs.IDGrok).Program
	note := screenLook(program)(screen)
	if note.State != string(CodexNeedsYou) || note.Asks != "Weekly usage limit reached. It resets in 6 days." {
		t.Errorf("state %q, asks %q", note.State, note.Asks)
	}
	if note.NotIdle != tmuxdesk.GrokLimitWhy {
		t.Errorf("not idle %q", note.NotIdle)
	}
	if note.Question.Read() {
		t.Errorf("the card can be answered: %+v", note.Question)
	}
	if after := screenLook(program)(grokRealScreen(t, "usage-limit-card-dismissed-80x24")); after.State != string(CodexIdle) || after.Asks != "" || after.NotIdle != "" {
		t.Errorf("once dismissed: %+v", after)
	}
}
