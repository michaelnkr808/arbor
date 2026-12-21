package tmuxdesk

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// Arbor is its own pane, not its session (a regression): an agent in
// another window of the session Arbor runs in passes checkTarget; Arbor's own
// pane does not, nor (when tmux does not name Arbor's pane) its session.
func TestCheckTargetIsPaneLevelInArborsSession(t *testing.T) {
	d, _ := answerDesk(t, claudeIdle)
	t.Setenv("FAKE_TMUX_OWN", "ag") // Arbor runs in session "ag", the agent's session
	env := func(ownPane string) func(string) string {
		return func(name string) string {
			switch name {
			case "TMUX":
				return "/tmp/tmux-1/default,1,0"
			case "TMUX_PANE":
				return ownPane
			}
			return ""
		}
	}
	ctx := context.Background()
	d.Getenv = env("%3") // Arbor in %3, the agent in %7 of the same session
	if err := d.checkTarget(ctx, agTarget, programs.ByProgram(ProgramClaude)); err != nil {
		t.Fatalf("an agent in another pane of Arbor's session was refused: %v", err)
	}
	d.Getenv = env("%7")
	if err := d.checkTarget(ctx, agTarget, programs.ByProgram(ProgramClaude)); err == nil || !strings.Contains(err.Error(), "own pane") {
		t.Errorf("Arbor's own pane: err = %v", err)
	}
	d.Getenv = env("") // tmux names no pane: the whole session is refused
	if err := d.checkTarget(ctx, agTarget, programs.ByProgram(ProgramClaude)); err == nil || !strings.Contains(err.Error(), "own session") {
		t.Errorf("Arbor's session with its pane unknown: err = %v", err)
	}
}
