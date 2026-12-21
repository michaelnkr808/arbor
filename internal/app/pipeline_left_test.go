package app

import (
	"strings"
	"testing"
)

func pipeLeaveAtARead(t *testing.T) *keyScene {
	t.Helper()
	sc := diaScene(t, "pipeline")
	m := sc.m
	pipeSelect(t, m, "#7")
	m.View()
	m.pipe.box, m.pipe.boxName = "claude:gone", "ghost"
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	m.View()
	if !strings.Contains(m.notice, "ghost is not on the diagram any more: pick an agent with j, k or Tab") || strings.Contains(m.notice, "keys go to") {
		t.Fatalf("the read after the agent left: notice %q", m.notice)
	}
	if _, n, ok := m.pipelineSelectedNode(); !ok || n.Name != "first" {
		t.Fatalf("the highlight is on %q, want the nearest box", n.Name)
	}
	return sc
}

func TestPipelineAfterALeaveNoAgentKeyActsUntilYouMove(t *testing.T) {
	for _, key := range []string{"r", "w", "enter", ":close"} {
		sc := pipeLeaveAtARead(t)
		m := sc.m
		tmux := len(sc.tmuxCalls(t))
		m.notice = ""
		var cmd any
		if key == ":close" {
			command(m, "close")
		} else if c := pressCmd(m, key); c != nil {
			cmd = c
		}
		if cmd != nil || m.agents.ReplyOpen() || m.tv.StopPending() || m.listQuestionOpen() || m.agents.IsShown() || len(sc.tmuxCalls(t)) != tmux {
			t.Errorf("%s after the leave acted: notice %q", key, m.notice)
		}
		if m.notice != "ghost left; pick an agent with j, k or Tab first" || m.one.overlay != ovPipeline {
			t.Errorf("%s after the leave: notice %q, overlay %q", key, m.notice, m.one.overlay.name())
		}
		if _, ok := m.pipelineAim(); ok {
			t.Errorf("%s after the leave: the keys still aim at an agent", key)
		}
	}
}

func TestPipelineAfterALeaveKeysActOnceYouMove(t *testing.T) {
	list := diaOnTheList(t, "first", func(m *Model) { press(m, "r") })
	sc := pipeLeaveAtARead(t)
	m := sc.m
	press(m, "j")
	press(m, "k")
	if aim, ok := m.pipelineAim(); !ok || aim.name != "first" {
		t.Fatalf("after j and k the keys go to %q (%v)", aim.name, ok)
	}
	before := len(sc.tmuxCalls(t))
	press(m, "r")
	m.View()
	if got := diaOutcomeOf(t, sc, before); got != list {
		t.Errorf("r after moving:\n pipeline %+v\n list     %+v", got, list)
	}
}
