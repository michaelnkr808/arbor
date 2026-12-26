package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A refusal on the name question (here: the name is taken) has to be visible
// while the question is open; the question used to cover the notice.
func TestNewIdentityNameRefusalStaysVisibleOnTheBottomLine(t *testing.T) {
	e := newDeskEnv(t)
	e.m.width, e.m.height = 120, 30
	makeNewIdentity(t, e, "Demo Shop Planning")
	e.m.lastAgentEdit = nil
	pickNewIdentity(t, e.m)
	e.m.agents.Inner().Prompt.Input.SetValue("Demo Shop Planning")
	pressCmd(e.m, "enter")
	if !e.m.agents.PromptOpen() {
		t.Fatal("the question closed")
	}
	view := ansi.Strip(e.m.View())
	if !strings.Contains(view, "already exists") || !strings.Contains(view, "New identity name") {
		t.Errorf("the refusal or the question is not on screen:\n%s", view)
	}
}
