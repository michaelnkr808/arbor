package main

import (
	"os"
	"testing"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	code := m.Run()
	unhide()
	os.Exit(code)
}

func TestOnlyAWordIsAReleaseWord(t *testing.T) {
	for _, c := range []struct {
		message, word string
		ok            bool
	}{
		{"WORK-UNTIL-job1 first job", "job1", true},
		{"WORK-UNTIL-asking then ask permission", "asking", true},
		{"WORK-UNTIL-a_B9", "a_B9", true},
		{"WORK-UNTIL- then", "", false},
		{"WORK-UNTIL-", "", false},
		{"WORK-UNTIL-../x", "", false},
		{"plain message", "", false},
	} {
		if word, ok := releaseWord(c.message); word != c.word || ok != c.ok {
			t.Errorf("releaseWord(%q) = %q, %v; want %q, %v", c.message, word, ok, c.word, c.ok)
		}
	}
}
