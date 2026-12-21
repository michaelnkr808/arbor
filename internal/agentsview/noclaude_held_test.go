package agentsview

import "testing"

func TestWithoutClaudeCodeAHeldMessageToAClaudeAgentWaits(t *testing.T) {
	r, _ := heldRig(t)
	r.hold(t, "first line")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("first line"))
	r.s.agents.ClaudeUnknown = true
	r.tick(t)
	if got := r.typed(); len(got) != 0 {
		t.Fatalf("typed while the Claude list is unknown: %q", got)
	}
	if all := r.heldFile(t); len(all) != 1 {
		t.Fatalf("held: %+v", all)
	}
	r.s.agents.ClaudeUnknown = false
	r.tick(t)
	if got := r.typed(); len(got) != 2 {
		t.Errorf("not sent once the list is known: %q", got)
	}
}
