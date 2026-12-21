package app

import (
	"strings"
	"testing"
)

func TestDOnARowOfAProgramWithItsOwnQuitThatArborDidNotStartIsRefused(t *testing.T) {
	for _, p := range append(append([]startedProgram{}, startedPrograms...), antigravityStarted) {
		e := startedProgramEnv(t, p)
		press(e.m, "d")
		if !strings.HasPrefix(e.m.notice, "Arbor didn't start this agent and can't tell which process it is, so it can't end it") || e.m.tv.StopPrompt() != "" {
			t.Errorf("%s: notice %q, prompt %q", p.name, e.m.notice, e.m.tv.StopPrompt())
		}
		for _, name := range []string{"kill-pane", "send-keys", "if-shell", "kill-session"} {
			if got := e.tmuxCallsNamed(t, name); len(got) != 0 {
				t.Errorf("%s: d reached the pane: %q", p.name, got)
			}
		}
	}
}
