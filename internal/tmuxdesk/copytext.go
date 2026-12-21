package tmuxdesk

import (
	"context"
	"errors"
	"strings"
)

// MaxCopyText is the longest text CopyText takes.
const MaxCopyText = 4096

// CopyText puts text in a new tmux buffer and, through tmux's own
// set-clipboard setting, on the terminal's clipboard (set-buffer -w).
func (d *Desk) CopyText(ctx context.Context, text string) error {
	if text == "" || len(text) > MaxCopyText || strings.ContainsRune(text, 0) {
		return errors.New("there is no text to copy, or it is too long")
	}
	_, err := d.tmux(ctx, d.Timeout, "set-buffer", "-w", "--", text)
	return err
}
