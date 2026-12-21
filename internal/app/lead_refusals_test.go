package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const codexDriveReason = "Arbor types into a Codex agent only when you reply; it never drives one on its own"

func claudeAndCodexEnv(t *testing.T, lead string) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	e.setSessions("cx")
	e.setPanes(codexPaneLine("cx", e.a.Path))
	e.listing(fakeSession{ID: "ag000010", Name: "boss", Cwd: e.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-boss"})
	setCapture(t, idleScreen)
	if lead != "" {
		if err := e.m.ws.SetProjectLead(e.a.ID, lead); err != nil {
			t.Fatal(err)
		}
	}
	e.poll(t)
	codexRowNamed(t, e.m, "cx")
	goView(e.m, common.ViewAgents)
	return e
}

func leadOf(e *deskEnv) string {
	p, _, _ := e.m.ws.ProjectByID(e.a.ID)
	return p.Lead
}

func TestLeadOnAClaudeRowSetsTheLead(t *testing.T) {
	e := claudeAndCodexEnv(t, "")
	selectAgent(t, e.m, "boss")
	command(e.m, "lead")
	if !strings.Contains(e.m.notice, "boss is now the lead") {
		t.Errorf("notice %q", e.m.notice)
	}
	if got := leadOf(e); got != "boss" {
		t.Errorf("lead %q", got)
	}
}

func TestLeadOnACodexRowSetsTheLead(t *testing.T) {
	e := claudeAndCodexEnv(t, "")
	e.m.agents.PointAgentsAt("codex:cx")
	command(e.m, "lead")
	if !strings.Contains(e.m.notice, "cx is now the lead") {
		t.Errorf("notice %q", e.m.notice)
	}
	if got := leadOf(e); got != "cx" {
		t.Errorf("lead %q", got)
	}
	if k := programs.ByID(programs.IDCodex); !k.Allows(programs.Drive) || k.Rule(programs.Drive).Reason != "" {
		t.Errorf("the table says %+v", k.Rule(programs.Drive))
	}
}

func TestAnOlderCodexLeadCanStillBeTakenOff(t *testing.T) {
	e := claudeAndCodexEnv(t, "cx")
	e.m.agents.PointAgentsAt("codex:cx")
	command(e.m, "lead")
	press(e.m, "y")
	if got := leadOf(e); got != "" {
		t.Errorf("lead %q after y; notice %q", got, e.m.notice)
	}
	if want := common.CleanLine(e.m.projectName(), 30) + " has no lead now"; e.m.notice != want {
		t.Errorf("notice %q, want %q", e.m.notice, want)
	}
}

func TestALeadSavedUnderAnotherSpellingIsTakenOffOnY(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(fakeSession{ID: "ag000010", Name: "my-lead", Cwd: e.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-my-lead"})
	setCapture(t, idleScreen)
	if err := e.m.ws.SetProjectLead(e.a.ID, "my.lead"); err != nil {
		t.Fatal(err)
	}
	e.poll(t)
	selectAgent(t, e.m, "my-lead")
	command(e.m, "lead")
	press(e.m, "y")
	if got := leadOf(e); got != "" {
		t.Errorf("the lead is still %q; notice %q", got, e.m.notice)
	}
	if want := common.CleanLine(e.m.projectName(), 30) + " has no lead now"; e.m.notice != want {
		t.Errorf("notice %q, want %q", e.m.notice, want)
	}
}
