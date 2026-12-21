package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestPauseOnAHeadingSkipsAnAgentWithABackgroundCommandUpFront(t *testing.T) {
	p := newPauseEnv(t)
	p.T = t
	solo := p.node("solo")
	pid := solo.Process.AgentPID
	if pid <= 1 {
		pid = solo.Process.TmuxPID
	}
	if pid <= 1 {
		t.Fatalf("solo has no process: %+v", solo.Process)
	}
	t.Cleanup(agentsview.SetBackgroundCommands(func(p int) ([]string, error) {
		if p == pid {
			return []string{"npm"}, nil
		}
		return nil, nil
	}))
	p.onHeading()
	if p.m.pauseAll == nil {
		t.Fatalf("no pane; notice %q", p.m.notice)
	}
	text := p.m.pauseAllText(120, 40)
	if !strings.Contains(text, "Pause 2 agents of") || !strings.Contains(text, "Skipped:") || !strings.Contains(text, "solo: a background command is still running (npm)") {
		t.Errorf("pane:\n%s", text)
	}
	p.run(t)
	if strings.Join(p.paused, " ") != "spec boss" {
		t.Errorf("paused %v", p.paused)
	}
}
