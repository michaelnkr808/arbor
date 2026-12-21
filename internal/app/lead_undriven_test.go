package app

import (
	"strings"
	"testing"
)

func TestLeadOnACodexAgentArborDidNotStartSaysArborCantNudgeOrDriveIt(t *testing.T) {
	e := claudeAndCodexEnv(t, "")
	e.m.agents.PointAgentsAt("codex:cx")
	command(e.m, "lead")
	if got := leadOf(e); got != "cx" || !strings.HasSuffix(e.m.notice, leadUndrivenNote) || !strings.Contains(e.m.notice, "cx is now the lead") {
		t.Errorf("lead %q, notice %q", got, e.m.notice)
	}

	sw := claudeAndCodexEnv(t, "boss")
	sw.m.agents.PointAgentsAt("codex:cx")
	command(sw.m, "lead")
	press(sw.m, "y")
	if got := leadOf(sw); got != "cx" || !strings.HasSuffix(sw.m.notice, leadUndrivenNote) || !strings.HasPrefix(sw.m.notice, "cx is now the lead") {
		t.Errorf("swap: lead %q, notice %q", got, sw.m.notice)
	}

	cl := claudeAndCodexEnv(t, "")
	selectAgent(t, cl.m, "boss")
	command(cl.m, "lead")
	if strings.Contains(cl.m.notice, leadUndrivenNote) {
		t.Errorf("a Claude lead: %q", cl.m.notice)
	}

	c := newCodexCloseEnv(t)
	selectAgent(t, c.m, c.name)
	command(c.m, "lead")
	if !strings.Contains(c.m.notice, "is now the lead") || strings.Contains(c.m.notice, leadUndrivenNote) {
		t.Errorf("a Codex agent Arbor started: %q", c.m.notice)
	}
}
