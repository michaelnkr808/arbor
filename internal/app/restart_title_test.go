package app

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestTheListTitleNeverSaysZeroAgentsBeforeArborHasLooked(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	m.showViewRaw(common.ViewAgents)
	if m.agents.Polled() {
		t.Fatal("the rig polled before the first look")
	}
	if s := oneScreenText(m); strings.Contains(s, "0 agents") || !strings.Contains(s, "looking for your agents") {
		t.Errorf("before the first look:\n%s", s)
	}
	e.poll(t)
	if s := oneScreenText(m); !strings.Contains(s, "0 agents") || strings.Contains(s, "looking for your agents") {
		t.Errorf("after the first look found none:\n%s", s)
	}
}

func TestTheListTitleCountsTheAgentsARestartStopped(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	stoppedAgent(t, m)
	e.poll(t)
	m.showViewRaw(common.ViewAgents)
	s := oneScreenText(m)
	if !strings.Contains(s, "bright-moss") || !strings.Contains(s, "· 1 agent") || strings.Contains(s, "0 agents") {
		t.Errorf("one agent stopped by a restart:\n%s", s)
	}
}

func listLinesWith(s, name string) int {
	c := 0
	for _, l := range strings.Split(s, "\n") {
		left, _, _ := strings.Cut(l, "││")
		if strings.Contains(left, name) {
			c++
		}
	}
	return c
}

func TestAnAgentARestartStoppedShowsFromTheFirstFrame(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	n, _ := stoppedAgent(t, m)
	n.StoppedByRestart = false
	m.showViewRaw(common.ViewAgents)
	for i := 0; i < 6; i++ {
		s := oneScreenText(m)
		if listLinesWith(s, "bright-moss") != 1 || !strings.Contains(s, "· 1 agent") || strings.Contains(s, "0 agents") {
			t.Fatalf("look %d:\n%s", i, s)
		}
		e.poll(t)
	}
	if !n.StoppedByRestart {
		t.Fatal("the polls never marked the agent as stopped by a restart")
	}
}

func lookingBesideLive(s, name string) bool {
	looking, all := 0, 0
	for _, l := range strings.Split(s, "\n") {
		left, _, _ := strings.Cut(l, "││")
		if strings.Contains(left, name) {
			all++
			if strings.Contains(left, "looking") {
				looking++
			}
		}
	}
	return looking > 0 && all > 1
}

func TestARunningAgentShowsOnceWhileArborLooks(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	n, _ := stoppedAgent(t, m)
	n.StoppedByRestart = false
	n.Process.TmuxPID = os.Getpid()
	n.ClaudeCwd = m.projectStore.proj.Path
	live := interactive("conv-a", "bright-moss", n.ClaudeCwd, os.Getpid(), "working", "busy")
	live.SessionID = n.ResumeID
	e.listing(live)
	m.showViewRaw(common.ViewAgents)
	for i := 0; i < 6; i++ {
		s := oneScreenText(m)
		if lookingBesideLive(s, "bright-moss") {
			t.Fatalf("look %d:\n%s", i, s)
		}
		e.poll(t)
	}
	if n.StoppedByRestart {
		t.Fatal("the running agent was marked as stopped by a restart")
	}
}
