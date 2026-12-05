package tmuxdesk

import (
	"context"
	"strings"
	"time"
)

// Naming tmux keys for people.
//
// The idea in plain words: tmux writes keys its own way ("C-b", "BTab",
// "Left"). Arbor shows them the way a person says them ("Ctrl-b",
// "Shift+Tab", "←"). The tmux prefix is Ctrl-b unless the owner changed it, so
// Arbor asks tmux for the real one instead of guessing.

// prefixRetryAfter is how long a failed read of the prefix waits before it is
// asked again (tmux may simply have no server running yet).
const prefixRetryAfter = 30 * time.Second

// prefixCache remembers the answer of TmuxPrefix for the life of the Desk.
type prefixCache struct {
	done    bool
	key     string // the display form, such as "Ctrl-b"
	triedAt time.Time
}

// TmuxPrefix reads the tmux prefix key ("tmux show -gv prefix") and returns it
// in display form, "Ctrl-b" for tmux's own C-b. The answer is cached once it
// has worked; a failed read is asked again after a pause, not on every call.
func (d *Desk) TmuxPrefix(ctx context.Context) (string, bool) {
	d.mu.Lock()
	cached := d.prefix
	d.mu.Unlock()
	if cached.done {
		return cached.key, cached.key != ""
	}
	if !cached.triedAt.IsZero() && time.Since(cached.triedAt) < prefixRetryAfter {
		return "", false
	}
	out, err := d.tmux(ctx, d.Timeout, "show", "-gv", "prefix")
	key := DisplayPrefix(strings.TrimSpace(out))
	d.mu.Lock()
	d.prefix = prefixCache{done: err == nil && key != "", key: key, triedAt: time.Now()}
	d.mu.Unlock()
	return key, err == nil && key != ""
}

// DisplayPrefix writes a tmux prefix key the way people say it ("C-b" is
// "Ctrl-b"). "None" (no prefix) and an empty answer give "".
func DisplayPrefix(raw string) string {
	return DisplayKey(raw)
}

// keyNames are tmux key names that are not one character, in words.
var keyNames = map[string]string{
	"BTab": "Shift+Tab", "Tab": "Tab", "Enter": "Enter", "Escape": "Esc",
	"Space": "Space", "BSpace": "Backspace", "DC": "Delete", "IC": "Insert",
	"Home": "Home", "End": "End", "PageUp": "Page Up", "PgUp": "Page Up",
	"PageDown": "Page Down", "PgDn": "Page Down",
	"Left": "←", "Right": "→", "Up": "↑", "Down": "↓",
}

// DisplayKey writes a tmux key name the way people say it: "C-b" is
// "Ctrl-b", "M-a" is "Alt-a", "S-F1" is "Shift-F1", "C-M-b" is "Ctrl-Alt-b",
// "BTab" is "Shift+Tab" and the arrows are drawn as arrows. "None" and an
// empty answer give "". A key it does not know is shown as tmux wrote it.
func DisplayKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "None" {
		return ""
	}
	var out []string
	for len(raw) > 2 && raw[1] == '-' {
		switch raw[0] {
		case 'C':
			out = append(out, "Ctrl")
		case 'M':
			out = append(out, "Alt")
		case 'S':
			out = append(out, "Shift")
		default:
			return strings.Join(append(out, raw), "-") // not a modifier: as tmux wrote it
		}
		raw = raw[2:]
	}
	if name, ok := keyNames[raw]; ok {
		raw = name
	}
	return strings.Join(append(out, raw), "-")
}
