package tmuxdesk

import (
	"context"
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type everyProgramPane struct {
	program, session, cmd string
	pane                  string
}

func everyProgramScene(t *testing.T) (*scene, []everyProgramPane) {
	t.Helper()
	sc := newScene(t)
	panes := []everyProgramPane{
		{program: ProgramOpenCode, session: "oc", cmd: "opencode"},
		{program: "grok", session: "gk", cmd: "grok"},
		{program: "agy", session: "ag2", cmd: "antigravity"},
		{program: "muse", session: "mu", cmd: "muse"},
	}
	for i := range panes {
		panes[i].pane = sc.srv.addSession(panes[i].session, panes[i].cmd, 800+10*i)
	}
	sc.start(sc.arbor)
	return sc, panes
}

func TestTheSidebarShowsAndPutsBackAnAgentOfEveryProgram(t *testing.T) {
	sc, panes := everyProgramScene(t)
	before := sc.srv.layout()
	for _, p := range panes {
		target := Target{PaneID: p.pane, Session: p.session}
		mustToggle(t, sc, target, p.program, Shown)
		if _, ok := sc.sb.Origins()[p.pane]; !ok {
			t.Errorf("%s: not shown beside Arbor", p.program)
		}
		mustToggle(t, sc, target, p.program, PutBack)
	}
	if after := sc.srv.layout(); after != before {
		t.Errorf("not put back:\n%s\nvs\n%s", before, after)
	}
}

func TestTheSidebarRefusesAPaneOfAnotherProgramThatNoLongerRunsIt(t *testing.T) {
	sc, panes := everyProgramScene(t)
	for _, p := range panes {
		i := sc.srv.model.paneIdx(p.pane)
		sc.srv.model.Panes[i].Cmd, sc.srv.model.Panes[i].Start = "zsh", "zsh"
	}
	sc.srv.save()
	for _, p := range panes {
		if _, err := sc.toggle(Target{PaneID: p.pane, Session: p.session}, p.program); !errors.Is(err, ErrNotAgent) {
			t.Errorf("%s: a shell was shown: %v", p.program, err)
		}
		if _, err := sc.toggle(Target{PaneID: p.pane, Session: "elsewhere"}, p.program); !errors.Is(err, ErrNotAgent) {
			t.Errorf("%s: a pane of another session was shown: %v", p.program, err)
		}
	}
	if _, err := sc.toggle(Target{PaneID: sc.arbor, Session: "desk"}, "grok"); err == nil {
		t.Error("Arbor's own pane was shown")
	}
	if sc.srv.ranAny("swap-pane") || sc.srv.ranAny("split-window") {
		t.Error("a refused show moved a pane")
	}
}

func TestTheSidebarRefusesAPaneThatRunsAnotherProgramThanTheOneAskedFor(t *testing.T) {
	sc, panes := everyProgramScene(t)
	for i, p := range panes {
		asked := panes[(i+1)%len(panes)].program
		if _, err := sc.toggle(Target{PaneID: p.pane, Session: p.session}, asked); !errors.Is(err, ErrNotAgent) {
			t.Errorf("a %s pane shown as %s: %v", p.program, asked, err)
		}
	}
	if sc.srv.ranAny("swap-pane") || sc.srv.ranAny("split-window") {
		t.Error("a refused show moved a pane")
	}
}

func TestShowingAnotherProgramDoesNotLetAnythingTypeIntoIt(t *testing.T) {
	sc, panes := everyProgramScene(t)
	for _, p := range panes {
		target := Target{PaneID: p.pane, Session: p.session}
		mustToggle(t, sc, target, p.program, Shown)
		typed := p.program == "agy" || p.program == "opencode" || p.program == "grok" || p.program == "muse"
		if err := sc.d.checkTarget(context.Background(), target, programs.ByProgram(p.program)); typed && err != nil {
			t.Errorf("%s: the typing check refused the agent shown beside: %v", p.program, err)
		} else if !typed && !errors.Is(err, ErrNotAgent) {
			t.Errorf("%s: the typing check let it through: %v", p.program, err)
		}
		mustToggle(t, sc, target, p.program, PutBack)
	}
}
