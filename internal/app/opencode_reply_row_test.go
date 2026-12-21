package app

import (
	"strings"
	"testing"
)

func TestTheKeyBarOnAnOpenCodeRowOffersReplyBranchAndFold(t *testing.T) {
	e := openCodeEnv(t)
	lines := strings.Split(oneScreenText(e.m), "\n")
	bar := lines[len(lines)-1]
	if !strings.Contains(bar, "r reply") || !strings.Contains(bar, "↵ open") || !strings.Contains(bar, "u fold") {
		t.Errorf("bar %q", bar)
	}
}

func TestAOnAnOpenCodeRowTypesNothing(t *testing.T) {
	e := openCodeEnv(t)
	press(e.m, "A")
	if e.m.notice != "Arbor never answers OpenCode's questions; answer them in its pane" {
		t.Errorf("notice %q", e.m.notice)
	}
	for _, name := range []string{"send-keys", "load-buffer", "paste-buffer"} {
		if got := e.tmuxCallsNamed(t, name); len(got) != 0 {
			t.Errorf("A reached the pane: %q", got)
		}
	}
}
