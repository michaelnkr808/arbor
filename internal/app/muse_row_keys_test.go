package app

import (
	"strings"
	"testing"
)

var museStarted = startedProgram{"muse", "Muse Code", "muse"}

func TestKeysOnAMuseCodeRowGiveItsReasonBeforeTheListIsRead(t *testing.T) {
	for key, want := range map[string]string{
		"w": "Arbor can't yet tell which Muse Code conversation is this agent's when the folder is shared",
		"P": "Only an agent with its own worktree can do that",
		"d": "Arbor didn't start this agent and can't tell which process it is, so it can't end it. Show it with Enter and quit it there",
		"b": "Arbor can't branch Muse Code agents yet: Muse Code copies a session only through /fork typed into the running agent, and Arbor does not type it",
		"u": "Arbor can't fold Muse Code agents yet",
	} {
		e := startedProgramEnv(t, museStarted)
		press(e.m, key)
		if e.m.notice != want {
			t.Errorf("%s: %q, want %q", key, e.m.notice, want)
		}
	}
}

func TestRestartOnAMuseCodeRowGivesItsReasonBeforeTheListIsRead(t *testing.T) {
	for _, c := range []string{"restart", "restart pg"} {
		e := startedProgramEnv(t, museStarted)
		command(e.m, c)
		if !strings.Contains(e.m.notice, "pg: not idle") {
			t.Errorf("%s: %q", c, e.m.notice)
		}
	}
}
