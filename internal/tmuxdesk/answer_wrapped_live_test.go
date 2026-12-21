package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// TestLiveWrappedAgent checks foregroundIn against the real tmux, ps and zsh:
// a stand-in "claude" (a copy of sleep) run by "zsh wrap.sh" without exec is
// accepted though tmux names zsh as the pane's program; the same stand-in
// started with & behind an interactive zsh is refused.
func TestLiveWrappedAgent(t *testing.T) {
	d, socket := liveSetup(t)
	if _, err := exec.LookPath("zsh"); err != nil {
		t.Skip("zsh is not installed: this live test drives an interactive zsh")
	}
	ctx := context.Background()
	dir := t.TempDir()
	claude := namedSleep(t, "claude")
	pidFile := filepath.Join(dir, "pid")
	wrap := filepath.Join(dir, "wrap.sh")
	if err := os.WriteFile(wrap, []byte("sh -c 'echo $$ > "+pidFile+"; exec "+claude+" 900'\necho wrapper-done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	liveTmux(t, socket, "-f", "/dev/null", "new-session", "-d", "-s", "wr", "-x", "120", "-y", "30", "zsh", "-f", "-i")
	pane := strings.TrimSpace(liveTmux(t, socket, "display-message", "-p", "-t", "=wr:", "#{pane_id}"))

	readPID := func() int {
		var pid int
		waitFor(t, "the stand-in's pid", 10*time.Second, func() bool {
			data, err := os.ReadFile(pidFile)
			pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			return err == nil && pid > 0
		})
		return pid
	}
	check := func() error {
		return d.checkTarget(ctx, Target{PaneID: pane, Session: "wr", PID: readPID()}, programs.ByProgram(ProgramClaude))
	}

	time.Sleep(500 * time.Millisecond) // let zsh draw its prompt
	liveTmux(t, socket, "send-keys", "-t", pane, "zsh "+wrap, "Enter")
	pid := readPID()
	waitFor(t, "the stand-in to run", 10*time.Second, func() bool {
		return strings.TrimSpace(liveTmux(t, socket, "display-message", "-p", "-t", pane, "#{pane_current_command}")) == "zsh"
	})
	if err := check(); err != nil {
		j, jerr := d.ReadJob(ctx, pid)
		parents, _ := d.ParentTable(ctx)
		t.Fatalf("the wrapped foreground stand-in (pid %d) was refused: %v\njob %+v %v\npane %s\nparents %d->%d->%d", pid, err, j, jerr,
			liveTmux(t, socket, "display-message", "-p", "-t", pane, "#{pane_id} #{pane_pid} #{pane_tty} #{pane_current_command} #{session_name}"), pid, parents[pid], parents[parents[pid]])
	}

	// End it; the interactive zsh is back at its prompt.
	liveTmux(t, socket, "send-keys", "-t", pane, "C-c", "")
	_ = os.Remove(pidFile)
	waitFor(t, "the wrapper to end", 10*time.Second, func() bool {
		_, err := d.ReadJob(ctx, pid)
		return err != nil
	})

	// Now in the background behind the interactive shell.
	liveTmux(t, socket, "send-keys", "-t", pane, "sh -c 'echo $$ > "+pidFile+"; exec "+claude+" 900' &", "Enter")
	bg := readPID()
	time.Sleep(500 * time.Millisecond)
	if err := check(); !errors.Is(err, ErrNotAgent) {
		t.Fatalf("the backgrounded stand-in (pid %d) was accepted: err = %v", bg, err)
	}
}
