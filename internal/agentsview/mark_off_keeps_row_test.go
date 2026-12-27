package agentsview

import "testing"

func cursorOn(t *testing.T, s *State, key, when string) {
	t.Helper()
	if r, ok := s.CursorRow(); !ok || r.Key != key {
		t.Errorf("%s the cursor is on %q (%v), want %s", when, r.Key, ok, key)
	}
}

func TestTakingTheSpecialistMarkOffKeepsTheRowUnderTheCursor(t *testing.T) {
	for _, parent := range []string{"boss", "spec1"} {
		s, h, alpha := underLeadState(t, "boss")
		if err := h.ws.AddWorker(alpha.ID, "w2", parent); err != nil {
			t.Fatal(err)
		}
		if err := h.ws.AddSpecialist(alpha.ID, "w2"); err != nil {
			t.Fatal(err)
		}
		s.reloadProjectInMemory(alpha.ID)
		s.agents.CursorKey = "claude:w2"
		cursorOn(t, s, "claude:w2", "before")
		s.SetProjectSpecialist()
		if storedProject(t, h.ws, alpha.ID).IsSpecialist("w2") {
			t.Fatal("w2 is still a specialist")
		}
		cursorOn(t, s, "claude:w2", "worker of "+parent+", mark off:")
		s.SetProjectSpecialist()
		if !storedProject(t, h.ws, alpha.ID).IsSpecialist("w2") {
			t.Errorf("worker of %s: the second :specialist did not undo the first", parent)
		}
		cursorOn(t, s, "claude:w2", "worker of "+parent+", mark back:")
	}
}

func TestTakingTheLeadOffKeepsTheRowUnderTheCursor(t *testing.T) {
	s, h, alpha := underLeadState(t, "w2")
	s.agents.CursorKey = "claude:w2"
	cursorOn(t, s, "claude:w2", "before")
	s.SetProjectLead()
	s.answerLeadSwap("y")
	if p := storedProject(t, h.ws, alpha.ID); p.Lead != "" {
		t.Fatalf("the lead is %q", p.Lead)
	}
	cursorOn(t, s, "claude:w2", "lead off:")
	s.SetProjectLead()
	if p := storedProject(t, h.ws, alpha.ID); p.Lead != "w2" {
		t.Errorf("the second :lead left the lead at %q", p.Lead)
	}
	cursorOn(t, s, "claude:w2", "lead back:")
}

func TestMovingTheLeadAwayFromAnOldWorkerKeepsItInSight(t *testing.T) {
	s, h, alpha := underLeadState(t, "w2")
	s.agents.CursorKey = "claude:spec2"
	s.SetProjectLead()
	s.answerLeadSwap("y")
	p := storedProject(t, h.ws, alpha.ID)
	if p.Lead != "spec2" || !p.IsSpecialist("w2") {
		t.Fatalf("%+v", p)
	}
	if !hasRow(s, "claude:w2") {
		t.Error("the old lead folded away")
	}
	cursorOn(t, s, "claude:spec2", "lead moved:")
}
