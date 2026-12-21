package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

// A failed agent's row says it failed, not done (Claude Code lists its
// session as ended with an error); a finished one still says done.
func TestOneScreenSaysFailedForAFailedAgent(t *testing.T) {
	if word, _ := oneStateOf(agentsview.Row{State: "failed"}); word != "failed" {
		t.Errorf("a failed agent's row says %q", word)
	}
	if word, _ := oneStateOf(agentsview.Row{State: "done"}); word != "done" {
		t.Errorf("a finished agent's row says %q", word)
	}
}
