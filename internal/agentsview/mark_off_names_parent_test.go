package agentsview

import "testing"

func TestTakingTheMarkOffNamesWhoTheAgentGoesUnder(t *testing.T) {
	for parent, want := range map[string]string{"spec1": "It goes back under spec1", "boss": "It stays under boss", "gone": "It stays under boss"} {
		s, h, alpha := underLeadState(t, "boss")
		if err := h.ws.AddWorker(alpha.ID, "aplain", parent); err != nil {
			t.Fatal(err)
		}
		if err := h.ws.AddSpecialist(alpha.ID, "aplain"); err != nil {
			t.Fatal(err)
		}
		s.reloadProjectInMemory(alpha.ID)
		s.agents.CursorKey = "claude:aplain"
		if got := s.SetProjectSpecialist(); got != "aplain is no longer a specialist of alpha. "+want {
			t.Errorf("a worker of %s: %q", parent, got)
		}
		cursorOn(t, s, "claude:aplain", "a worker of "+parent+":")
	}
}
