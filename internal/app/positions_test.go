package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

// :lead on a second agent asks on the bottom line, and the keys answer it
// through the app's question routing: n leaves the lead, y swaps it and makes
// the old lead a specialist; :specialist (and :specialist again, which takes it back) run from the
// palette.
func TestPaletteLeadSwapAndSpecialist(t *testing.T) {
	sc := catchScene(t, 160, 45)
	m := sc.m
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	command(m, "lead")
	other := ""
	cursorWhere(t, sc, func(name string, head bool, id string) bool {
		if !head && id == sc.a.ID && name != "needy" {
			other = name
			return true
		}
		return false
	})
	command(m, "lead")
	if first, rest := m.nodePrompt(); !strings.Contains(first+" "+rest, "Make "+other+" the lead and needy a specialist? y yes") {
		t.Fatalf("no question on the bottom line: %q %q (notice %q)", first, rest, m.notice)
	}
	press(m, "n")
	if m.agents.LeadOf(sc.a.ID) != "needy" || m.agents.PromptOpen() {
		t.Fatalf("n: lead %q, question open %v", m.agents.LeadOf(sc.a.ID), m.agents.PromptOpen())
	}
	command(m, "lead")
	press(m, "y")
	if m.agents.LeadOf(sc.a.ID) != other {
		t.Fatalf("y: lead %q, notice %q", m.agents.LeadOf(sc.a.ID), m.notice)
	}
	p, _, _ := m.ws.ProjectByID(sc.a.ID)
	if !p.IsSpecialist("needy") {
		t.Errorf("the old lead is not a specialist: %+v", p)
	}
	cursorWhere(t, sc, func(name string, head bool, _ string) bool { return name == "needy" && !head })
	command(m, "specialist")
	if p, _, _ := m.ws.ProjectByID(sc.a.ID); p.IsSpecialist("needy") || !strings.Contains(m.notice, "no longer a specialist") {
		t.Errorf("specialist again: %q %+v", m.notice, p)
	}
	command(m, "specialist")
	if p, _, _ := m.ws.ProjectByID(sc.a.ID); !p.IsSpecialist("needy") || !strings.Contains(m.notice, "now a specialist") {
		t.Errorf("specialist: %q %+v", m.notice, p)
	}
	if agentsview.StageLeadSwap.IsQuestion() == false {
		t.Error("the swap question has a text box")
	}
}
