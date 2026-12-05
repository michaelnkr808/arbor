package claudecode

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTimeout(t *testing.T) {
	f := newFake(t)
	f.Timeout = 200 * time.Millisecond
	t.Setenv("FAKE_CLAUDE_SLEEP", "5")
	begin := time.Now()
	_, err := f.List(bg, ListOptions{})
	var ce *Error
	if !errors.As(err, &ce) || !ce.TimedOut {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if time.Since(begin) > 3*time.Second {
		t.Errorf("the call took %v; the timeout did not stop it", time.Since(begin))
	}
}

func TestCancelledContextSaysCancelled(t *testing.T) {
	f := newFake(t)
	t.Setenv("FAKE_CLAUDE_SLEEP", "5")
	ctx, cancel := context.WithCancel(bg)
	time.AfterFunc(100*time.Millisecond, cancel)
	begin := time.Now()
	_, err := f.List(ctx, ListOptions{})
	if err == nil || !strings.Contains(err.Error(), "cancelled") || strings.Contains(err.Error(), "signal") {
		t.Fatalf("err = %v, want a plain 'cancelled'", err)
	}
	if time.Since(begin) > 3*time.Second {
		t.Error("cancel did not stop the call")
	}
}

func TestNotInstalled(t *testing.T) {
	c := New()
	c.Bin = "/no/such/claude"
	if c.Available() {
		t.Error("Available should be false")
	}
	if _, err := c.List(bg, ListOptions{}); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("err = %v", err)
	}
}

func TestFailureTextKeepsLastLinesOfBothStreams(t *testing.T) {
	var out, errText []string
	for i := 1; i <= 12; i++ {
		out = append(out, "out"+string(rune('a'+i)))
	}
	errText = append(errText, "the real reason\x1b[31m!")
	got := failureText([]byte(strings.Join(out, "\n")), []byte(strings.Join(errText, "\n")))
	lines := strings.Split(got, "\n")
	if len(lines) != maxFailureLines {
		t.Errorf("got %d lines: %q", len(lines), got)
	}
	if lines[len(lines)-1] != "the real reason!" {
		t.Errorf("stderr should come last and be cleaned: %q", got)
	}
}

func TestWorktreeDir(t *testing.T) {
	cases := []struct {
		name, cwd, tree, want string
	}{
		// alive: cwd already is the worktree
		{"alive", "/r/.claude/worktrees/w1", "w1", "/r/.claude/worktrees/w1"},
		// stopped: cwd is the repository root
		{"stopped", "/r", "w1", "/r/.claude/worktrees/w1"},
		// the project itself lives in a worktree folder: the name does not match, so join
		{"project inside a worktree", "/p/.claude/worktrees/proj", "arbor-x", "/p/.claude/worktrees/proj/.claude/worktrees/arbor-x"},
		// the same project, session alive
		{"alive inside a worktree", "/p/.claude/worktrees/proj/.claude/worktrees/arbor-x", "arbor-x", "/p/.claude/worktrees/proj/.claude/worktrees/arbor-x"},
		{"no worktree name", "/r", "", ""},
		{"no cwd", "", "w1", ""},
	}
	for _, c := range cases {
		if got := (Session{Cwd: c.cwd}).WorktreeDir(c.tree); got != c.want {
			t.Errorf("%s: WorktreeDir(%q, %q) = %q, want %q", c.name, c.cwd, c.tree, got, c.want)
		}
	}
}
