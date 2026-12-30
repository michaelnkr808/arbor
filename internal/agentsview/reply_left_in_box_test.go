package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

var leftInBoxWords = map[string]struct{ env, says, row string }{
	"stopped": {
		"FAKE_TMUX_PANEINFO=$(printf 'ag\\tzsh\\t100\\tclaude'); export FAKE_TMUX_PANEINFO",
		"was not sent, since ag was stopped before Enter was pressed: continue it first (fg in its pane), then send or clear the text that waits in its input box",
		"was stopped before Enter was pressed: continue it first (fg in its pane)",
	},
	"copy mode": {
		"FAKE_TMUX_INMODE=1; export FAKE_TMUX_INMODE",
		"is sitting unsent in ag's input box, since its pane is in copy mode: press q there, then send or clear it",
		"its pane is in copy mode: press q there",
	},
}

func (r *answerRig) refusesEnter(t *testing.T, env string) {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
case "$*" in *"send-keys -t "*" Enter"*)
	: > '` + dir + `/refused'
	printf '%s\n' "$*" | sed -n 's/.*display-message -p \([A-Za-z-]*\).*/\1/p'
	exit 0 ;;
esac
if [ -e '` + dir + `/refused' ]; then
	` + env + `
fi
exec '` + r.s.desk.TmuxBin + `' "$@"
`
	r.s.desk.TmuxBin = filepath.Join(dir, "tmux")
	if err := os.WriteFile(r.s.desk.TmuxBin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestAReplyLeftInTheBoxSaysWhyItsEnterWasNotPressed(t *testing.T) {
	for name, c := range leftInBoxWords {
		t.Run(name, func(t *testing.T) {
			r := newAnswerRig(t, idleClaudeScreen)
			r.refusesEnter(t, c.env)
			cmd, _ := r.key("r")
			r.run(t, cmd)
			r.typeText("echo hi")
			r.setScreens(t, "_7", idleClaudeScreen, typedClaude("echo hi"))
			cmd, _ = r.key("enter")
			r.run(t, cmd)
			if want := "The message " + c.says; r.h.notice != want {
				t.Errorf("the notice is %q, want %q", r.h.notice, want)
			}
		})
	}
}

func TestAHeldMessageLeftInTheBoxSaysWhyItsEnterWasNotPressed(t *testing.T) {
	for name, c := range leftInBoxWords {
		t.Run(name, func(t *testing.T) {
			r, _ := heldRig(t)
			r.hold(t, "echo hi")
			r.refusesEnter(t, c.env)
			r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("echo hi"))
			r.tick(t)
			if want := "The held message for ag " + c.says + ". Arbor won't send it again by itself"; r.h.notice != want {
				t.Errorf("the notice is %q, want %q", r.h.notice, want)
			}
			r.reread(t)
			if row := r.s.HeldLine(r.cursor(t)); !strings.Contains(row, c.row) {
				t.Errorf("the row is %q, want %q", row, c.row)
			}
		})
	}
}

func TestAnAnswerLeftInTheBoxSaysStoppedOrCopyMode(t *testing.T) {
	for cause, want := range map[error]string{
		tmuxdesk.ErrStoppedInBox: "The message was not sent, since the agent was stopped before Enter was pressed: continue it first (fg in its pane)",
		tmuxdesk.ErrLeftInBox:    "The message is sitting unsent in the agent's input box; open the agent to send or clear it",
	} {
		if got := answerFailure("send the reply", leftWith{cause}); !strings.HasPrefix(got, want) {
			t.Errorf("%v: %q, want %q", cause, got, want)
		}
	}
}

type leftWith struct{ cause error }

func (e leftWith) Error() string { return e.cause.Error() }
func (e leftWith) Unwrap() []error {
	return []error{tmuxdesk.ErrLeftInBox, tmuxdesk.ErrPasteTried, e.cause}
}
