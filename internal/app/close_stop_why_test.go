package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestACloseSaysWhyItsOwnStopWasRefusedWhateverElseTheLineSays(t *testing.T) {
	r := newCloseEnv(t)
	inner := closeStop
	closeStop = func(m *Model, key string) tea.Cmd {
		t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return []string{"npm"}, nil }))
		cmd := inner(m, key)
		m.notice = "Settings saved"
		return cmd
	}
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.finish(t, "spec")
	if want := "Not closed: spec: a background command is still running (npm)"; r.stops != 1 || len(r.starts) != 0 || r.m.closing.phase != closeNone || !strings.HasPrefix(r.m.notice, want) {
		t.Errorf("stops %d starts %v phase %v notice %q, want %q", r.stops, r.starts, r.m.closing.phase, r.m.notice, want)
	}
	if log := closeLogText(r.m); !strings.Contains(log, "refused (spec: a background command is still running (npm)") {
		t.Errorf("log:\n%s", log)
	}
}

func TestACloseWhoseStopFailedNamesTheAgentOnce(t *testing.T) {
	r := newCloseEnv(t)
	r.realStop = true
	r.ask(t, "spec")
	r.set(t, "spec", "working")
	r.finish(t, "spec")
	if !strings.HasPrefix(r.m.notice, "Not closed: spec: ") || strings.Contains(r.m.notice, "Not paused") || strings.Count(r.m.notice, "spec: ") != 1 {
		t.Errorf("notice %q", r.m.notice)
	}
}
