package app

import (
	"strings"
	"testing"
)

func TestRestartOnACodexRowStillWaitsForTheAgentList(t *testing.T) {
	e := newDeskEnv(t)
	e.setSessions("codex-one")
	e.setPanes(codexPaneLine("codex-one", e.a.Path))
	e.listing()
	e.set("agents.json", "not json")
	for i := 0; i < 6; i++ {
		e.poll(t)
	}
	if e.m.agents.Polled() {
		t.Fatal("the agent list was read")
	}
	if got := strings.Join(rowNames(e.m), "\n"); !strings.Contains(got, "codex-one") {
		t.Fatalf("rows %v", got)
	}
	for _, c := range []string{"restart", "restart codex-one"} {
		command(e.m, c)
		if e.m.notice == "Arbor hasn't read the agent list yet; try again in a moment" {
			t.Errorf("%s: %q", c, e.m.notice)
		}
	}
}
