package app

import (
	"strings"
	"testing"
)

var antigravityStarted = startedProgram{"agy", "Antigravity", "antigravity"}

func TestKeysOnAnAntigravityRowGiveItsReasonBeforeTheListIsRead(t *testing.T) {
	for key, want := range map[string]string{
		"w": "Arbor can't yet tell which Antigravity conversation is this agent's when the folder is shared",
		"P": "Only an agent with its own worktree can do that",
		"d": "Arbor didn't start this agent and can't tell which process it is, so it can't end it. Show it with Enter and quit it there",
		"b": "Arbor can't branch Antigravity agents yet",
		"u": "Arbor can't fold Antigravity agents yet",
	} {
		e := startedProgramEnv(t, antigravityStarted)
		press(e.m, key)
		if e.m.notice != want {
			t.Errorf("%s: %q, want %q", key, e.m.notice, want)
		}
	}
}

func TestRestartOnAnAntigravityRowGivesItsReasonBeforeTheListIsRead(t *testing.T) {
	for _, c := range []string{"restart", "restart pg"} {
		e := startedProgramEnv(t, antigravityStarted)
		command(e.m, c)
		if !strings.Contains(e.m.notice, "pg: not idle") {
			t.Errorf("%s: %q", c, e.m.notice)
		}
	}
}
