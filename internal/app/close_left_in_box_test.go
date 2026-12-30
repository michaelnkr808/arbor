package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestACloseWhoseEnterWasNotPressedSaysTheAgentWasStoppedOrItsPaneIsInCopyMode(t *testing.T) {
	for name, c := range map[string]struct {
		env, says, log string
	}{
		"stopped": {"FAKE_TMUX_PANEINFO=$(printf 'lead\\tzsh\\t100\\tclaude'); export FAKE_TMUX_PANEINFO",
			"Not closed: spec was stopped before Arbor pressed Enter; continue it first (fg in its pane), then send /close, which waits in its input box, or clear the box. Arbor restarts nothing",
			"it was stopped before Arbor pressed Enter; continue it first"},
		"copy mode": {"FAKE_TMUX_INMODE=1; export FAKE_TMUX_INMODE",
			"Not closed: /close was left in spec's input box without Enter (its pane is in copy mode); press q there, then send it yourself or clear the box. Arbor restarts nothing",
			"its pane is in copy mode"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCloseEnv(t)
			selectAgent(t, r.m, "spec")
			colon(r.m, "close")
			d, _ := autopilotDesk(t, claudeEmpty, claudeEmpty, claudeTyped(CloseText))
			dir := t.TempDir()
			script := `#!/bin/sh
case "$*" in *"send-keys -t "*" Enter"*)
	: > '` + dir + `/refused'
	printf '%s\n' "$*" | sed -n 's/.*display-message -p \([A-Za-z-]*\).*/\1/p'
	exit 0 ;;
esac
if [ -e '` + dir + `/refused' ]; then
	` + c.env + `
fi
exec '` + d.TmuxBin + `' "$@"
`
			d.TmuxBin = filepath.Join(dir, "tmux")
			if err := os.WriteFile(d.TmuxBin, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			r.m.leadSendFn = newAutopilotSender(d).SendCommand
			r.m.closing.target = autopilotTestTarget
			closeStep(r.m, pressCmd(r.m, "y"))
			if r.m.notice != c.says {
				t.Errorf("the notice is %q, want %q", r.m.notice, c.says)
			}
			if log := closeLogText(r.m); strings.Contains(log, "screen changed") || !strings.Contains(log, c.log) {
				t.Errorf("the log says %s", log)
			}
		})
	}
}

func leftInTheBox(why error) error {
	return fmt.Errorf("%w: %w: %w", tmuxdesk.ErrPasteTried, tmuxdesk.ErrLeftInBox, why)
}

func TestEachProgramsCloseSaysWhatHoldsTheTextInItsBox(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		for why, want := range map[error]struct{ log, todo string }{
			tmuxdesk.ErrStoppedInBox: {"it was stopped before Arbor pressed Enter", "continue it first (fg in its pane), then send "},
			tmuxdesk.ErrPaneInMode:   {"without Enter (its pane is in copy mode)", "press q there, then send it yourself or clear the box"},
		} {
			for _, left := range []bool{false, true} {
				c := turnCloseOf(t, k.ID, "specialist")
				c.show(t, c.idle)
				c.send.fail = maybeSentError{left: left, cause: leftInTheBox(why)}
				c.plan(t)
				closeStep(c.m, pressCmd(c.m, "y"))
				if log := closeLogText(c.m); !strings.Contains(log, want.log) || !strings.Contains(log, want.todo) || strings.Contains(log, "screen changed") || strings.Contains(log, "could not see") {
					t.Errorf("%v: the log says\n%s", why, log)
				}
				if todo := strings.Join(closeLeftEach(c.m.home.closeSaid.left), " "); !strings.Contains(todo, want.todo) {
					t.Errorf("%v: Home says %q, want %q", why, todo, want.todo)
				}
			}
		}
	})
}

func TestACloseSaysWhatStoodInTheWayAfterEnter(t *testing.T) {
	for why, want := range map[error]string{
		tmuxdesk.ErrStoppedInBox: "Arbor pressed Enter, but the agent was stopped before the screen showed whether it ran; continue it first (fg in its pane)",
		tmuxdesk.ErrPaneInMode:   "Arbor pressed Enter, but its pane went into copy mode before the screen showed whether it ran; press q there",
	} {
		if got := closeMaybeWhy(maybeSentError{cause: fmt.Errorf("%w: %w", tmuxdesk.ErrEnterPressed, why)}); got != want {
			t.Errorf("%v: %q, want %q", why, got, want)
		}
	}
}

func TestAMessageLeftInTheBoxSaysTheAgentWasStoppedOrItsPaneIsInCopyMode(t *testing.T) {
	for why, want := range map[error]string{
		tmuxdesk.ErrStoppedInBox: "the agent was stopped before Enter was pressed and must be continued first (fg in its pane): ",
		tmuxdesk.ErrPaneInMode:   "the agent's pane is in copy mode (press q there): ",
	} {
		err := maybeSentError{left: true, cause: leftInTheBox(why)}
		if text := err.Error(); text != want+errPasteLeft.Error() || !errors.Is(err, autopilot.ErrMaybeSent) {
			t.Errorf("%q, want %q first", text, want)
		}
	}
}
