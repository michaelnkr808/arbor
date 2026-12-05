package ui

import (
	"strconv"
	"strings"
)

// WrapPaneAt is WrapPane for a pane that scrolls: it starts offset lines down
// (clamped to what exists) and, when more lines are left than fit, ends with a
// line that says how many are hidden and which keys scroll. The second result
// is the largest offset, so the caller can keep its own offset inside it.
func WrapPaneAt(text string, width, height, offset int) (string, int) {
	lines := WrapText(SafeText(strings.ReplaceAll(text, "\r", "")), width)
	if height <= 0 || len(lines) <= height {
		return strings.Join(lines, "\n"), 0
	}
	// With a scroll hint the pane shows height-1 text lines, so the largest
	// offset leaves the last line at the bottom of those.
	body := height - 1
	maxOffset := len(lines) - body
	offset = min(max(offset, 0), maxOffset)
	shown := append([]string(nil), lines[offset:offset+body]...)
	hidden := len(lines) - offset - body
	hint := "-- end (Shift+Up scrolls back) --"
	if hidden > 0 {
		hint = "-- " + strconv.Itoa(hidden) + " more lines: Shift+Down scrolls --"
	}
	return strings.Join(append(shown, hint), "\n"), maxOffset
}
