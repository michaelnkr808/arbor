package app

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestHomeMakesNoClaimWhileARestartIsBeingReadThenSaysIt(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	n, _ := stoppedAgent(t, m)
	n.StoppedByRestart = false
	m.homeAtStart()
	s := screenText(m)
	if strings.Contains(s, "nothing needs you") || strings.Contains(s, "checking") || strings.Contains(s, "stopped by a restart") {
		t.Fatalf("Home while the restart is being read:\n%s", s)
	}
	for i := 0; i < 6 && !n.StoppedByRestart; i++ {
		e.poll(t)
	}
	if !n.StoppedByRestart {
		t.Fatalf("the polls never marked the agent as stopped by a restart")
	}
	s = screenText(m)
	if strings.Contains(s, "nothing needs you") || strings.Contains(s, "checking which agents") || !strings.Contains(s, "1 agent stopped by a restart · R restores it") {
		t.Fatalf("Home once the restart is read:\n%s", s)
	}
	if strings.Count(s, "stopped by a restart") != 1 {
		t.Errorf("Home says it twice:\n%s", s)
	}
}

func TestHomeOnAnOrdinaryStartNeverMentionsARestart(t *testing.T) {
	homeAuto = true
	t.Cleanup(func() { homeAuto = false })
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	n, _ := stoppedAgent(t, m)
	n.StoppedByRestart = false
	n.Process.TmuxPID = os.Getpid()
	e.listing(interactive("conv-a", "bright-moss", n.ClaudeCwd, os.Getpid(), "working", "busy"))
	m.homeAtStart()
	for i := 0; i < 6; i++ {
		s := screenText(m)
		if strings.Contains(s, "stopped by a restart") || strings.Contains(s, "checking") {
			t.Fatalf("poll %d: Home mentions a restart on an ordinary start:\n%s", i, s)
		}
		e.poll(t)
	}
	if n.StoppedByRestart {
		t.Fatalf("the running agent was marked as stopped by a restart")
	}
	if s := screenText(m); !strings.Contains(s, "nothing needs you") {
		t.Fatalf("Home once the agents are known:\n%s", s)
	}
}
