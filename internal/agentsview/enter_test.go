package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// These tests are for Enter inside Arbor (Revision 13): a tmux agent is shown
// beside Arbor and focus moves into it; a --bg session opens an attach split.

// The hint names the owner's own key, read from tmux (and cached by the poll).
func TestRightPaneHintNamesTheOwnersFocusKey(t *testing.T) {
	r, _ := liveRig(t)
	keys := filepath.Join(t.TempDir(), "keys")
	if err := os.WriteFile(keys, []byte("bind-key -T prefix BTab select-pane -L\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_KEYS", keys)
	t.Setenv("FAKE_TMUX_PREFIX", "C-a")
	r.s.desk.FocusKey(context.Background())
	d := r.s.tmuxDetail(ui.ClaudeDetail{}, claudecode.Session{ID: "s1"}, "ag")
	if !strings.Contains(d.Hint, "Ctrl-a Shift+Tab returns to this list") {
		t.Errorf("hint = %q", d.Hint)
	}
}

// Enter on a tmux agent does what v does: shows it and moves focus into it.
func TestEnterShowsTheAgentAndMovesFocusIntoIt(t *testing.T) {
	r, fs := liveRig(t)
	fs.outcome = tmuxdesk.Shown
	if cmd, used := r.key("enter"); !used || cmd != nil {
		t.Fatalf("enter: used %v cmd %v", used, cmd != nil)
	}
	want := tmuxdesk.Target{PaneID: "%7", Session: "ag", PID: 4242}
	if len(fs.toggles) != 1 || fs.toggles[0] != want || fs.programs[0] != tmuxdesk.ProgramClaude {
		t.Fatalf("toggles %+v programs %q, want %+v", fs.toggles, fs.programs, want)
	}
	if fs.focuses != 1 {
		t.Errorf("focus moved %d times, want 1", fs.focuses)
	}
	for _, w := range []string{"prefix ← back to the list"} {
		if !strings.Contains(r.h.notice, w) {
			t.Errorf("notice %q lacks %q", r.h.notice, w)
		}
	}
	if len(r.h.logs) != 1 || !strings.HasPrefix(r.h.logs[0], "live view: showed ") {
		t.Errorf("logs = %q", r.h.logs)
	}

	// Enter on the shown agent puts it back, and focus stays where it is.
	fs.outcome = tmuxdesk.PutBack
	r.key("enter")
	if len(fs.toggles) != 2 || fs.focuses != 1 || !strings.Contains(r.h.notice, "back where it came from") {
		t.Errorf("enter again: toggles %d focuses %d notice %q", len(fs.toggles), fs.focuses, r.h.notice)
	}

	// Enter on another agent swaps (the sidebar says Switched) and focuses it.
	fs.outcome = tmuxdesk.Switched
	r.key("enter")
	if fs.focuses != 2 || !strings.Contains(r.h.notice, "back to the list") {
		t.Errorf("swap: focuses %d notice %q", fs.focuses, r.h.notice)
	}
}

func TestEnterNeverSwitchesOrAttachesToATmuxSession(t *testing.T) {
	r, fs := liveRig(t)
	fs.outcome = tmuxdesk.Shown
	cmd, _ := r.key("enter")
	if cmd != nil {
		t.Error("enter on a tmux agent returned a command (a hand-over or a switch)")
	}
	if strings.Contains(r.h.notice, "Press enter again") {
		t.Errorf("the old two-step is back: %q", r.h.notice)
	}
	data, _ := os.ReadFile(r.log) // the fake tmux's log: one call per line
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "switch-client") || strings.HasPrefix(line, "attach-session") {
			t.Errorf("a key left Arbor: %q", line)
		}
	}
}

func TestEnterKeepsEveryRefusalOfV(t *testing.T) {
	t.Run("outside tmux", func(t *testing.T) {
		r, fs := liveRig(t)
		r.s.desk.Getenv = func(string) string { return "" }
		r.key("enter")
		if r.h.notice != tmuxdesk.NotInTmuxText || len(fs.toggles) != 0 {
			t.Errorf("notice %q toggles %d", r.h.notice, len(fs.toggles))
		}
	})
	t.Run("Arbor's own session", func(t *testing.T) {
		r, fs := liveRig(t)
		r.s.agents.OwnSession = "ag"
		r.key("enter")
		if len(fs.toggles) != 0 || !strings.Contains(r.h.notice, "Arbor runs in") {
			t.Errorf("toggles %d notice %q", len(fs.toggles), r.h.notice)
		}
	})
	t.Run("the sidebar refuses", func(t *testing.T) {
		r, fs := liveRig(t)
		fs.err = tmuxdesk.ErrNotAgent
		r.key("enter")
		if !strings.Contains(r.h.notice, "isn't running the agent any more") || fs.focuses != 0 {
			t.Errorf("notice %q focuses %d", r.h.notice, fs.focuses)
		}
	})
	t.Run("focus can't move", func(t *testing.T) {
		r, fs := liveRig(t)
		fs.outcome = tmuxdesk.Shown
		fs.focusErr = errors.New("no such pane")
		r.key("enter")
		if !strings.Contains(r.h.notice, "couldn't move into it") || !strings.Contains(r.h.notice, "no such pane") {
			t.Errorf("notice = %q", r.h.notice)
		}
	})
}

// ---- background sessions: Enter opens an attach split ----
