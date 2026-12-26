package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAGrokAgentAtItsApprovalPromptNeedsYou(t *testing.T) {
	screen := grokRealScreen(t, "approval-command-composed-from-source")
	if state, _ := GrokScreen(screen); state != CodexNeedsYou {
		t.Fatalf("state %q", state)
	}
	note := screenLook(programs.ByID(programs.IDGrok).Program)(screen)
	if note.State != string(CodexNeedsYou) || note.Asks != "Grok Build asks for your permission: Remove the hello-arbor folder rm -r hello-arbor" || !note.Question.Read() || note.Rests {
		t.Errorf("note %+v", note)
	}
}

func TestAGrokSessionOpenedFromItsDashboardIsIdleOnItsRow(t *testing.T) {
	if state, model := GrokScreen(grokRealScreen(t, "dashboard-idle-composed-from-a-look")); state != CodexIdle || model != "Grok 4.7" {
		t.Errorf("state %q, model %q", state, model)
	}
	if state, _ := GrokScreen(grokRealScreen(t, "dashboard-running-composed-from-source")); state == CodexIdle {
		t.Error("a session with something to stop reads idle")
	}
}
