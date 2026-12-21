package app

import (
	"strings"
	"testing"
)

func TestBAndUOnAnOpenCodeRowStartedWithoutASessionOfArborsSayWhy(t *testing.T) {
	for key, want := range map[string]string{
		"b": "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one",
		"u": "Only an agent with its own worktree can be folded",
	} {
		e := openCodeEnv(t)
		press(e.m, key)
		if e.m.notice != want {
			t.Errorf("%s: %q, want %q", key, e.m.notice, want)
		}
		for _, name := range []string{"kill-pane", "send-keys", "kill-session", "load-buffer", "paste-buffer", "new-session", "new-window"} {
			if got := e.tmuxCallsNamed(t, name); len(got) != 0 {
				t.Errorf("%s reached tmux: %q", key, got)
			}
		}
	}
}

func TestTheKeyBarOnAnOpenCodeRowOffersBranchAndFold(t *testing.T) {
	e := openCodeEnv(t)
	lines := strings.Split(oneScreenText(e.m), "\n")
	bar := lines[len(lines)-1]
	if !strings.Contains(bar, "b branch") || !strings.Contains(bar, "r reply") || !strings.Contains(bar, "u fold") {
		t.Errorf("bar %q", bar)
	}
}
