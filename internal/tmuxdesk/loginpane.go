package tmuxdesk

import (
	"context"
	"errors"
	"strings"
)

// LoginPaneSize is the share of Arbor's pane the sign-in pane takes.
const LoginPaneSize = "50%"

// OpenLoginPane runs script (for sh -c) in a new pane beside the pane own,
// which is Arbor's. The pane takes the keyboard so a login that asks
// something can be answered, and closes when the script ends, whatever
// remain-on-exit says. It returns the new pane's id.
func (d *Desk) OpenLoginPane(ctx context.Context, own, script string) (string, error) {
	if !paneIDPattern.MatchString(own) {
		return "", errors.New("Arbor's own pane is not known, so there is no place to open the sign-in")
	}
	out, err := d.tmux(ctx, d.Timeout, "split-window", "-h", "-l", LoginPaneSize, "-t", own, "-P", "-F", "#{pane_id}", "sh", "-c", script)
	if err != nil {
		return "", err
	}
	pane := strings.TrimSpace(out)
	if !paneIDPattern.MatchString(pane) {
		return "", errors.New("tmux did not say which pane it made")
	}
	_, _ = d.tmux(ctx, d.Timeout, "set-option", "-p", "-t", pane, "remain-on-exit", "off")
	return pane, nil
}
