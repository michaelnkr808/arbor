package tmuxdesk

import (
	"context"
	"errors"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// Two Arbor windows in one tmux session (review of the pane-level rule): the
// other Arbor's pane is never a target, neither when tmux names Arbor as its
// program nor when a claude that Arbor runs as its own child (a headless
// claude -p) sits below it in that pane.
func TestAnotherArborsPaneIsNeverATarget(t *testing.T) {
	ctx := context.Background()
	inSession := func(d *Desk) {
		t.Setenv("FAKE_TMUX_OWN", "ag") // this Arbor runs in session "ag" too
		d.Getenv = func(name string) string {
			switch name {
			case "TMUX":
				return "/tmp/tmux-1/default,1,0"
			case "TMUX_PANE":
				return "%3" // this Arbor's pane; the other Arbor is in %7
			}
			return ""
		}
	}
	args := map[int]string{4242: "claude -p summarise", 300: "/usr/local/bin/arbor --config-dir /x", 100: "-zsh"}
	reader := func(_ context.Context, pids []int) (map[int]string, error) {
		out := map[int]string{}
		for _, p := range pids {
			out[p] = args[p]
		}
		return out, nil
	}

	t.Run("the pane's program is Arbor", func(t *testing.T) {
		d, _ := answerDesk(t, claudeIdle)
		inSession(d)
		t.Setenv("FAKE_TMUX_PANEINFO", "ag	arbor	100	arbor")
		if err := d.checkTarget(ctx, agTarget, programs.ByProgram(ProgramClaude)); !errors.Is(err, errArborPane) {
			t.Errorf("err = %v, want errArborPane", err)
		}
	})
	t.Run("a claude below an Arbor in the pane", func(t *testing.T) {
		d, _ := answerDesk(t, claudeIdle)
		inSession(d)
		d.ReadProcessTable = func(context.Context) (map[int]int, error) {
			return map[int]int{4242: 300, 300: 100, 100: 1}, nil
		}
		d.ReadArgs = reader
		if err := d.checkTarget(ctx, agTarget, programs.ByProgram(ProgramClaude)); !errors.Is(err, errArborPane) {
			t.Errorf("err = %v, want errArborPane", err)
		}
		if _, err := d.Reply(ctx, agTarget, ProgramClaude, "hi"); err == nil {
			t.Error("replied into another Arbor's pane")
		}
	})
	t.Run("a claude below a plain program is still an agent", func(t *testing.T) {
		d, _ := answerDesk(t, claudeIdle)
		inSession(d)
		d.ReadProcessTable = func(context.Context) (map[int]int, error) {
			return map[int]int{4242: 300, 300: 100, 100: 1}, nil
		}
		args[300] = "bash run-claude.sh"
		defer func() { args[300] = "/usr/local/bin/arbor --config-dir /x" }()
		d.ReadArgs = reader
		if err := d.checkTarget(ctx, agTarget, programs.ByProgram(ProgramClaude)); err != nil {
			t.Errorf("err = %v, want none", err)
		}
	})
}
