package tmuxdesk

import (
	"context"
	"errors"
	"strconv"
)

// CapturePaneStyled is CapturePaneByID with the text's attributes kept as
// escape sequences (capture-pane -e), so a caller can tell dim or inverse
// text (Claude's placeholder and cursor) from plain typed text. The autopilot
// (internal/app/autopilot.go) reads Claude's input box with it.
func (d *Desk) CapturePaneStyled(ctx context.Context, paneID string, lines int) (string, error) {
	if !paneIDPattern.MatchString(paneID) {
		return "", errors.New("not a pane id Arbor can read: " + paneID)
	}
	lines = min(max(lines, 1), maxCaptureLines)
	out, err := d.tmux(ctx, d.Timeout, "capture-pane", "-p", "-e", "-t", paneID, "-S", "-"+strconv.Itoa(lines))
	if err != nil {
		return "", err
	}
	return tailBytes(out, MaxCaptureBytes), nil
}
