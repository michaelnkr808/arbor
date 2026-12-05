package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
)

func TestAgentsViewCursorStartsOnTheOpenProjectsFirstAgent(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(
		working("b0000001", "other-work", e.b.Path),
		working("a0000001", "mine", e.a.Path),
	)
	e.poll(t)
	goView(e.m, common.ViewAgents)
	if row, ok := e.m.agents.CursorRow(); !ok || row.Name != "mine" {
		t.Errorf("the cursor should start on the open project's agent, got %+v", row)
	}
}
