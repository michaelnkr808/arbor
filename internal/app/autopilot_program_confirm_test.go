package app

import (
	"strings"
	"testing"
)

func TestTheAutopilotConfirmNamesTheLimitOfTheAgentsProgram(t *testing.T) {
	for what, build := range map[string]func(t *testing.T) (*deskEnv, string){
		"codex":    func(t *testing.T) (*deskEnv, string) { c := newCodexCloseEnv(t); return c.deskEnv, c.name },
		"opencode": func(t *testing.T) (*deskEnv, string) { c := newOCCloseEnv(t); return c.deskEnv, c.name },
	} {
		e, name := build(t)
		selectAgent(t, e.m, name)
		command(e.m, "autopilot")
		if e.m.autopilot.pending == nil {
			t.Fatalf("%s: no confirm: %q", what, e.m.notice)
		}
		text := strings.Join(strings.Fields(e.m.autopilotText(200, 60)), " ")
		want := map[string][]string{
			"codex":    {"until Codex's weekly plan limit or :autopilot off", "at Codex's weekly plan limit (90% of the week used"},
			"opencode": {"until the OpenCode spending cap or :autopilot off", "at the OpenCode spending cap ($2.00 spent under autopilot in 24 hours"},
		}[what]
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s: the confirm lacks %q:\n%s", what, w, text)
			}
		}
		if strings.Contains(text, "weekly usage hard stop") {
			t.Errorf("%s: the confirm names Claude's hard stop:\n%s", what, text)
		}
	}
}

func TestTheStaleBriefReadMarksALeadArborDidNotStart(t *testing.T) {
	e := claudeAndCodexEnv(t, "cx")
	e.m.leadKeep.live = true
	cmd := e.m.leadKeepTick()
	if cmd == nil {
		t.Fatal("no read")
	}
	msg := cmd().(leadKeepMsg)
	if len(msg.facts) != 1 || !msg.facts[0].Undriven {
		t.Errorf("facts %+v", msg.facts)
	}
}
