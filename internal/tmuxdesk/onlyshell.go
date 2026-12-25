package tmuxdesk

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// OnlyShell reports whether pane holds nothing but its shell now: tmux names a
// shell as its program, the pane's own process is that shell, and the shell
// itself is the foreground job on the pane's terminal (no job, such as a
// wrapper script or a claude, is in front of it). It is how Arbor tells that
// an agent run under a wrapper shell has quit and left only the shell, as a
// plain agent's pane would have closed. false on any doubt.
func (d *Desk) OnlyShell(ctx context.Context, pane string) bool {
	return d.ReadPane(ctx, pane).OnlyShell
}

type PaneRead struct {
	Known     bool
	Dead      bool
	OnlyShell bool
	Other     bool
}

func (d *Desk) ReadPane(ctx context.Context, pane string) PaneRead {
	if !paneIDPattern.MatchString(pane) {
		return PaneRead{}
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t#{pane_pid}\t#{pane_dead}\t#{pane_current_command}")
	if err != nil {
		return PaneRead{}
	}
	f := strings.SplitN(strings.TrimRight(out, "\n"), "\t", 4)
	if len(f) != 4 || f[0] != pane {
		return PaneRead{}
	}
	switch f[2] {
	case "1":
		return PaneRead{Known: true, Dead: true}
	case "0":
	default:
		return PaneRead{}
	}
	program := filepath.Base(strings.TrimPrefix(strings.TrimSpace(f[3]), "-"))
	if program == "" || program == "." {
		return PaneRead{}
	}
	if !shells[program] {
		return PaneRead{Known: true, Other: !agentProgram(program)}
	}
	pid, err := strconv.Atoi(f[1])
	if err != nil || pid <= 1 {
		return PaneRead{}
	}
	front, known := d.shellInFront(ctx, pid, pane)
	if !known {
		return PaneRead{}
	}
	return PaneRead{Known: true, OnlyShell: front}
}

func agentProgram(program string) bool {
	if programs.ByProgram(program).Known() || ClaudeAt([]string{program, ProgramClaude}) >= 0 {
		return true
	}
	return claudeVersion(program)
}

func claudeVersion(program string) bool {
	return strings.Contains(program, ".") && strings.Trim(program, "0123456789.") == ""
}

func (d *Desk) shellInFront(ctx context.Context, pid int, pane string) (front, known bool) {
	if d.ReadJob == nil {
		return false, false
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t#{pane_tty}")
	if err != nil {
		return false, false
	}
	id, tty, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	if id != pane || !strings.HasPrefix(tty, "/dev/") {
		return false, false
	}
	job, err := d.ReadJob(ctx, pid)
	if err != nil || job.PGID <= 1 || job.TTY == "" || "/dev/"+strings.TrimPrefix(job.TTY, "/dev/") != tty {
		return false, false
	}
	return job.PGID == job.TPGID, true
}
