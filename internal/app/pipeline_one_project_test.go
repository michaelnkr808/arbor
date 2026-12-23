package app

import (
	"strings"
	"testing"
)

func TestPipelineDonePanelListsOnlyTheShownProject(t *testing.T) {
	sc := diaScene(t, "pipeline")
	pipeAgentInSecondProject(t, sc)
	m := sc.m
	if s := oneScreenText(m); !strings.Contains(s, "old DONE") {
		t.Fatalf("the done panel of proj-005 does not list its worker's DONE:\n%s", s)
	}
	press(m, "]")
	s := oneScreenText(m)
	if !strings.Contains(s, "proj-006") {
		t.Fatalf("] did not show proj-006:\n%s", s)
	}
	if strings.Contains(s, "old DONE") || strings.Contains(s, "worker DONE") {
		t.Errorf("proj-006's done panel lists proj-005's DONE:\n%s", s)
	}
	press(m, "d")
	if s := oneScreenText(m); !m.pipe.doneOpen || strings.Contains(s, "old DONE") {
		t.Errorf("d on proj-006 lists proj-005's DONE:\n%s", s)
	}
	press(m, "d")
	press(m, "[")
	press(m, "d")
	if s := oneScreenText(m); !strings.Contains(s, "old DONE") {
		t.Errorf("d on proj-005 does not list its own DONE:\n%s", s)
	}
}

func TestPipelineSpecialistThatStopsSaysItStopped(t *testing.T) {
	sc := flowTeamScene(t)
	m := sc.m
	flowTeamBox(t, m, "needy")
	m.pipe.box, m.pipe.boxName = "claude:needy-was-running", "sleepy"
	m.pipe.reading = false
	feed(m, m.pipelineRead())
	const want = "sleepy stopped; pick an agent with j, k or Tab first"
	if m.notice != want {
		t.Errorf("a read after the specialist stopped: notice %q, want %q", m.notice, want)
	}
	if _, n, ok := m.pipelineSelectedNode(); !ok || n.Name != "sleepy" || n.Words != "not running" {
		t.Errorf("the highlight is on %+v, want the stopped specialist's dashed box", n)
	}
	for _, key := range []string{"r", "w", "enter"} {
		tmux := len(sc.tmuxCalls(t))
		m.notice = ""
		if cmd := pressCmd(m, key); cmd != nil || m.agents.ReplyOpen() || m.tv.StopPending() || len(sc.tmuxCalls(t)) != tmux {
			t.Errorf("%s after the specialist stopped acted", key)
		}
		if m.notice != want {
			t.Errorf("%s after the specialist stopped: notice %q", key, m.notice)
		}
	}
	press(m, "j")
	if m.pipe.left != "" {
		t.Errorf("j did not end the wait for a pick")
	}
}
