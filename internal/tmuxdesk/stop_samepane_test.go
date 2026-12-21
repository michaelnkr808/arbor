package tmuxdesk

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func typedClaudePane(t *testing.T, d *Desk, run func(...string) string, name string) (pane string, shellPID, claudePID int) {
	t.Helper()
	var args []string
	if shell, err := exec.LookPath("zsh"); err == nil {
		args = []string{shell, "-f"}
	} else if shell, err := exec.LookPath("bash"); err == nil {
		args = []string{shell, "--norc", "--noprofile", "-i"}
	} else if shell, err := exec.LookPath("sh"); err == nil {
		args = []string{shell, "-i"}
	} else {
		t.Skip("no shell to run as the pane's interactive shell")
	}
	dir := t.TempDir()
	claude := namedSleep(t, "claude")
	out := run(append([]string{"new-session", "-d", "-s", name, "-c", dir, "-P", "-F", "#{pane_id}\t#{pane_pid}"}, args...)...)
	p, pid, _ := strings.Cut(strings.TrimSpace(out), "\t")
	shellPID, _ = strconv.Atoi(pid)
	pane = p
	time.Sleep(300 * time.Millisecond)
	run("send-keys", "-t", pane, "-l", claude+" 600")
	run("send-keys", "-t", pane, "Enter")
	ctx := context.Background()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		parents, err := d.ParentTable(ctx)
		if err == nil {
			var below []int
			for child := range parents {
				if parents[child] == shellPID {
					below = append(below, child)
				}
			}
			args, _ := d.ProcessArgs(ctx, below)
			for pid, line := range args {
				if strings.HasPrefix(line, claude+" ") {
					claudePID = pid
				}
			}
		}
		cmd := strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_current_command}"))
		if claudePID > 0 && !shells[cmd] {
			if j, err := d.ReadJob(ctx, claudePID); err == nil && j.PGID == j.TPGID && j.PGID != shellPID {
				return pane, shellPID, claudePID
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("the typed claude did not start (pane %s, shell %d, claude %d, tmux says %q)", pane, shellPID, claudePID,
		strings.TrimSpace(run("display-message", "-p", "-t", pane, "#{pane_current_command}")))
	return
}

func TestStopStartedStopsAClaudeTypedAtTheShellInThePane(t *testing.T) {
	d, run := privateDesk(t)
	pane, shellPID, claudePID := typedClaudePane(t, d, run, "z5")
	out, err := d.StopStarted(context.Background(), "z5", pane, claudePID)
	if err != nil || out != Stopped {
		t.Fatalf("stop = %v %v, want Stopped", out, err)
	}
	if alive(t, d, claudePID) {
		t.Error("the agent still runs")
	}
	if !alive(t, d, shellPID) || !d.paneExists(context.Background(), pane) || !hasSessionNamed(run, "z5") {
		t.Error("the shell, its pane or its session was stopped")
	}
}
