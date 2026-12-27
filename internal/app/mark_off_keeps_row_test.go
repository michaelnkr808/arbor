package app

import "testing"

func TestTakingAMarkOffAnOldWorkerLeavesItUnderTheCursor(t *testing.T) {
	for _, word := range []string{"specialist", "lead"} {
		e := specialistScene(t, true)
		m := e.m
		selectAgent(t, m, "solo")
		if err := m.ws.AddWorker(e.a.ID, "solo", "boss"); err != nil {
			t.Fatal(err)
		}
		if word == "lead" {
			if err := m.ws.SwapProjectLead(e.a.ID, "solo", "boss"); err != nil {
				t.Fatal(err)
			}
		} else if err := m.ws.AddSpecialist(e.a.ID, "solo"); err != nil {
			t.Fatal(err)
		}
		e.poll(t)
		marked := func() bool {
			p, _, _ := m.ws.ProjectByID(e.a.ID)
			return p.Lead == "solo" || p.IsSpecialist("solo")
		}
		for _, want := range []bool{false, true} {
			command(m, word)
			if word == "lead" && !want {
				press(m, "y")
			}
			if marked() != want {
				t.Fatalf(":%s: marked %v, want %v, notice %q", word, !want, want, m.notice)
			}
			e.poll(t)
			m.View()
			drawnRow(t, m, "solo")
			if r, ok := m.agents.CursorRow(); !ok || r.Name != "solo" {
				t.Errorf(":%s, marked %v: the cursor is on %q (%v)", word, want, r.Name, ok)
			}
		}
	}
}
