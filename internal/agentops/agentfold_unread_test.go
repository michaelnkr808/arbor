package agentops

import "testing"

func TestAFoldWaitsWhileItsIdleParentsScreenWasNotRead(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	before := git(t, r.repo, "rev-parse", "main")
	r.parent.ClaudeState = "idle"
	row := RestartRow{Key: r.parent.LiveKey, Name: "parent", State: "idle", Unread: true}
	r.h.restartRows = []RestartRow{row}
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || r.h.notice != parentUnknownNotice {
		t.Fatalf("open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	r.h.restartRows[0].Unread = false
	r.open(t)
	r.h.restartRows[0].Unread = true
	r.press(t, "y")
	if git(t, r.repo, "rev-parse", "main") != before || r.h.notice != parentUnknownNotice+"; nothing was merged" {
		t.Fatalf("at y: notice %q", r.h.notice)
	}
}
