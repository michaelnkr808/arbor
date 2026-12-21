package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestAnEmptyProjectHeadingDoesNotOfferTheJump(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("b0000001", "beta", e.b.Path))
	e.poll(t)
	autoClock(e.m)
	e.m.Update(windowSize(160, 45))
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	if bar := bottomLine(e.m); !strings.Contains(bar, "jump to its agent") {
		t.Fatalf("a project with an agent lost its jump hint: %q", bar)
	}
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	bar := bottomLine(e.m)
	if strings.Contains(bar, "jump to its agent") || !strings.Contains(bar, "c start") {
		t.Errorf("the bottom line on an empty project: %q", bar)
	}
	press(e.m, "enter")
	if !strings.Contains(e.m.notice, "c starts an agent in it") {
		t.Errorf("Enter on an empty project said %q", e.m.notice)
	}
}

func TestAHeadingWhoseOnlyAgentIsStoppedByARestartKeepsItsHints(t *testing.T) {
	e := newDeskEnv(t)
	stoppedAgent(t, e.m)
	e.poll(t)
	autoClock(e.m)
	e.m.Update(windowSize(160, 45))
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	if ctx := e.m.agents.HintContext(); ctx != ui.HintAgentsHead {
		t.Errorf("a heading with a stopped agent has the hints %q, want %q", ctx, ui.HintAgentsHead)
	}
	press(e.m, "enter")
	if strings.Contains(e.m.notice, "c starts an agent in it") {
		t.Errorf("Enter on a heading with an agent said %q", e.m.notice)
	}
}
