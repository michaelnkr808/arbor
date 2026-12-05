package tmuxdesk

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
)

// OnlyShell reports whether pane holds nothing but its shell now: tmux names a
// shell as its program, the pane's own process is that shell, and the shell
// itself is the foreground job on the pane's terminal (no job, such as a
// wrapper script or a claude, is in front of it). It is how Arbor tells that
// an agent run under a wrapper shell has quit and left only the shell, as a
// plain agent's pane would have closed. false on any doubt.
func (d *Desk) OnlyShell(ctx context.Context, pane string) bool {
	if !paneIDPattern.MatchString(pane) || d.ReadJob == nil {
		return false
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t#{pane_pid}\t#{pane_dead}\t#{pane_current_command}")
	if err != nil {
		return false
	}
	f := strings.SplitN(strings.TrimRight(out, "\n"), "\t", 4)
	if len(f) != 4 || f[0] != pane || f[2] == "1" || !shells[filepath.Base(strings.TrimPrefix(strings.TrimSpace(f[3]), "-"))] {
		return false
	}
	pid, err := strconv.Atoi(f[1])
	if err != nil || pid <= 1 {
		return false
	}
	return d.foregroundIn(ctx, pid, pane)
}
