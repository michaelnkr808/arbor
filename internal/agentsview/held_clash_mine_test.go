package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestHeldClashWithThisWindowsOwnHoldDoesNotBlameAnotherWindow(t *testing.T) {
	r, now := heldRig(t)
	r.setScreens(t, "_7", workingClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	box := r.s.agents.Answer.Reply
	if box.Hold != holdNew {
		t.Fatalf("hold %v", box.Hold)
	}
	r.typeText("mine")
	e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: box.HoldProject, Agent: "ag", Shown: "s1",
		Program: "claude", Pane: "%7", PID: 4242, Text: "earlier", At: now.UTC()}
	r.s.handleHeld(r.s.saveHeld(e, false, "", box.Who)().(heldMsg))
	r.s.agents.Answer.Held.reading = false
	cmd, _ = r.key("enter")
	r.runHeld(t, cmd)
	if strings.Contains(r.h.notice, "Another window") || !strings.Contains(r.h.notice, "This window already held a message for ag meanwhile") {
		t.Errorf("notice %q", r.h.notice)
	}
	if strings.Contains(r.h.notice, "under the row") {
		t.Errorf("notice %q", r.h.notice)
	}
	if head := r.s.ReplyLines(); strings.Contains(head[1], "Another window") || strings.Contains(head[1], "under the row") {
		t.Errorf("header %q", head[:3])
	}
}
