package tmuxdesk

import (
	"context"
	"fmt"
	"strings"
)

func (d *Desk) StopEndedPane(ctx context.Context, name, pane string, pid int) (StopOutcome, error) {
	if !ValidName(name) || !paneIDRe.MatchString(pane) || pid <= 0 {
		return 0, fmt.Errorf("%w: Arbor has no record of starting it (session, pane and process)", ErrNotStartedHere)
	}
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{session_name}\t#{pane_id}\t#{pane_dead}\t#{?#{"+pidOption+"},1,0}\t"+pidStampCond(pid))
	if err != nil {
		if noServer(err) {
			return AlreadyGone, nil
		}
		return 0, err
	}
	taken, found, dead, noted, match := false, false, false, false, false
	session := ""
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 5 {
			continue
		}
		if f[0] == name {
			taken = true
		}
		if f[1] == pane {
			found, session = true, f[0]
			dead, noted, match = f[2] == "1", f[3] == "1", f[4] == "1"
		}
	}
	switch {
	case !found && taken:
		return NameTaken, nil
	case !found:
		return AlreadyGone, nil
	case !dead:
		return 0, fmt.Errorf("%w: pane %s runs a program again, so it was left as it is", ErrNotStartedHere, pane)
	case !noted:
		return 0, fmt.Errorf("%w: pane %s has ended, and it has no record of Arbor's from the start, so it was left as it is (close it in tmux if you no longer need its last screen)", ErrNotStartedHere, pane)
	case !match:
		return 0, fmt.Errorf("%w: pane %s has ended, and the record Arbor left on it when it started the agent does not match that agent's process, so it was left as it is", ErrNotStartedHere, pane)
	case session != name:
		return 0, fmt.Errorf("%w: its pane has moved to another session", ErrNotStartedHere)
	}
	cond := fmt.Sprintf("#{&&:#{&&:#{pane_dead},%s},#{==:#{session_name},%s}}", pidStampCond(pid), name)
	others, _ := d.tmux(ctx, d.Timeout, "list-panes", "-s", "-t", "="+name, "-F", "#{pane_id}")
	if _, err := d.tmux(ctx, d.Timeout, "if-shell", "-F", "-t", pane, cond, "kill-pane -t "+pane); err != nil {
		return 0, err
	}
	if d.paneExists(ctx, pane) {
		return 0, fmt.Errorf("%w: pane %s changed just before it was closed; nothing was closed", ErrNotStartedHere, pane)
	}
	if len(strings.Fields(others)) > 1 {
		_, _ = d.tmux(ctx, d.Timeout, "set-option", "-t", "="+name+":", leftOption, pane)
	}
	return Stopped, nil
}
