package tmuxdesk

import (
	"context"
	"errors"
	"strings"
)

func (d *Desk) PaneLook(ctx context.Context, paneID string) (screen, title string, err error) {
	if !paneIDPattern.MatchString(paneID) {
		return "", "", errors.New("not a pane id Arbor can read: " + paneID)
	}
	out, err := d.tmux(ctx, d.Timeout, "capture-pane", "-p", "-t", paneID, ";", "display-message", "-p", "-t", paneID, "#{pane_title}")
	if err != nil {
		return "", "", err
	}
	out = strings.TrimSuffix(out, "\n")
	at := strings.LastIndexByte(out, '\n')
	return tailBytes(out[:at+1], MaxCaptureBytes), out[at+1:], nil
}
