package tmuxdesk

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// paneIDPattern matches a tmux pane id.
var paneIDPattern = regexp.MustCompile(`^%[0-9]+$`)

var paneSizePattern = regexp.MustCompile(`^(%[0-9]+) ([0-9]+x[0-9]+)(?: ([0-9]+))?$`)

const (
	// MaxCaptureBytes caps what CapturePane returns, so a pane full of very
	// long lines cannot fill memory.
	MaxCaptureBytes = 64 * 1024
	// maxCaptureLines caps how many lines back CapturePane may ask tmux for.
	maxCaptureLines = 500
)

// CapturePane returns the text of the last lines lines of the pane in the tmux
// session called session: what you would see if you looked at it. It is plain
// text (no color or escape codes) and read only: nothing is typed into the
// session. When the text is longer than MaxCaptureBytes the newest part is kept.
//
// The name must pass ValidName. The target is "=name:": the "=" makes tmux
// match the session name exactly, and the colon is needed because capture-pane
// wants a pane target (a bare "=name" is refused with "can't find pane"); it
// then reads the session's active pane.
func (d *Desk) CapturePane(ctx context.Context, session string, lines int) (string, error) {
	if !ValidName(session) {
		return "", errors.New("not a session name Arbor can read: " + session)
	}
	lines = min(max(lines, 1), maxCaptureLines)
	out, err := d.tmux(ctx, d.Timeout, "capture-pane", "-p", "-t", "="+session+":", "-S", "-"+strconv.Itoa(lines))
	if err != nil {
		return "", err
	}
	return tailBytes(out, MaxCaptureBytes), nil
}

// CapturePaneByID is CapturePane for one pane, named by its tmux id (such as
// "%12", from CodexPanes). A session can have several panes; this reads exactly
// the one asked for. The id must be "%" and digits, so it cannot be a flag or
// another kind of target.
func (d *Desk) CapturePaneByID(ctx context.Context, paneID string, lines int) (string, error) {
	if !paneIDPattern.MatchString(paneID) {
		return "", errors.New("not a pane id Arbor can read: " + paneID)
	}
	lines = min(max(lines, 1), maxCaptureLines)
	out, err := d.tmux(ctx, d.Timeout, "capture-pane", "-p", "-t", paneID, "-S", "-"+strconv.Itoa(lines))
	if err != nil {
		return "", err
	}
	return tailBytes(out, MaxCaptureBytes), nil
}

// tailBytes keeps the last limit bytes of s, starting on a character boundary.
func tailBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	s = s[len(s)-limit:]
	for len(s) > 0 && !utf8.RuneStart(s[0]) {
		s = s[1:]
	}
	return s
}

func (d *Desk) PaneSizes(ctx context.Context) (map[string]string, error) {
	sizes, _, err := d.PaneSizesAndPIDs(ctx)
	return sizes, err
}

func (d *Desk) PaneSizesAndPIDs(ctx context.Context) (sizes map[string]string, pids map[string]int, err error) {
	out, err := d.tmux(ctx, d.Timeout, "list-panes", "-a", "-F", "#{pane_id} #{pane_width}x#{pane_height} #{pane_pid}")
	if err != nil {
		return nil, nil, err
	}
	sizes, pids = map[string]string{}, map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		if m := paneSizePattern.FindStringSubmatch(line); m != nil {
			sizes[m[1]] = m[2]
			if pid, err := strconv.Atoi(m[3]); err == nil {
				pids[m[1]] = pid
			}
		}
	}
	return sizes, pids, nil
}

// CapturePaneJoined is CapturePaneByID with wrapped lines joined back into the
// one line they were (tmux's -J). A narrow pane breaks a long status line in
// two; joined, it is still one line a caller can recognise.
func (d *Desk) CapturePaneJoined(ctx context.Context, paneID string, lines int) (string, error) {
	if !paneIDPattern.MatchString(paneID) {
		return "", errors.New("not a pane id Arbor can read: " + paneID)
	}
	lines = min(max(lines, 1), maxCaptureLines)
	out, err := d.tmux(ctx, d.Timeout, "capture-pane", "-p", "-J", "-t", paneID, "-S", "-"+strconv.Itoa(lines))
	if err != nil {
		return "", err
	}
	return tailBytes(out, MaxCaptureBytes), nil
}
