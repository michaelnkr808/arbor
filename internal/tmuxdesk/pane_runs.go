package tmuxdesk

import (
	"context"
	"errors"
	"strings"
)

func (d *Desk) PaneRuns(ctx context.Context, paneID string, pid int) (bool, error) {
	now, err := d.PanePID(ctx, paneID)
	if PaneGone(err) {
		return false, nil
	}
	return err == nil && now == pid, err
}

func PaneGone(err error) bool {
	return err != nil && (errors.Is(err, ErrNotAgent) || noServer(err) || strings.Contains(err.Error(), "can't find pane"))
}

func (d *Desk) PaneSession(ctx context.Context, paneID string) (string, error) {
	if !paneIDPattern.MatchString(paneID) {
		return "", errors.New("not a pane Arbor can read")
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", paneID, "#{pane_id}\t#{session_name}")
	if err != nil {
		return "", err
	}
	id, session, _ := strings.Cut(strings.TrimRight(out, "\r\n"), "\t")
	if id != paneID {
		return "", ErrNotAgent
	}
	return session, nil
}
