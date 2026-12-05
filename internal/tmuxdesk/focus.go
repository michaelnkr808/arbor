package tmuxdesk

import (
	"context"
	"strings"
	"time"
)

// The way back to Arbor's list.
//
// The idea in plain words: when Enter shows an agent beside Arbor, the
// keyboard moves into the agent. To get back to Arbor's list the owner uses
// their own tmux pane key (tmux's default is prefix then the left arrow). That
// key is bound to the command "select-pane -L", so Arbor reads the real
// binding from tmux and names it, instead of guessing.

// focusRetryAfter is how long a failed read waits before it is asked again.
const focusRetryAfter = 30 * time.Second

// FocusFallback is what Arbor says when the binding can't be read.
const FocusFallback = "prefix ←"

// focusCache remembers the answer of FocusKey for the life of the Desk.
type focusCache struct {
	done    bool
	phrase  string
	triedAt time.Time
}

// FocusKey reads the key that moves focus one pane to the left and returns it
// ready to show, such as "Ctrl-b ←" (the prefix, then the key) or "Alt-h" (a
// key that needs no prefix). When tmux can't be asked or has no such binding
// it returns FocusFallback and false. A good answer is cached; a failed one is
// asked again after a pause.
func (d *Desk) FocusKey(ctx context.Context) (string, bool) {
	d.mu.Lock()
	c := d.focus
	d.mu.Unlock()
	if c.done {
		return c.phrase, true
	}
	if !c.triedAt.IsZero() && time.Since(c.triedAt) < focusRetryAfter {
		return FocusFallback, false
	}
	phrase, found := "", false
	out, err := d.tmux(ctx, d.Timeout, "list-keys")
	if err == nil {
		var table, key string
		table, key, found = focusBindingIn(out)
		if found {
			phrase = DisplayKey(key)
			if table == "prefix" {
				name, ok := d.TmuxPrefix(ctx)
				if !ok {
					name = "prefix"
				}
				phrase = name + " " + phrase
			}
		}
	}
	d.mu.Lock()
	d.focus = focusCache{done: found, phrase: phrase, triedAt: time.Now()}
	d.mu.Unlock()
	if !found {
		return FocusFallback, false
	}
	return phrase, true
}

// FocusPhrase is the answer of FocusKey when it is already known, else the
// fallback. It never asks tmux, so it is safe to call while drawing.
func (d *Desk) FocusPhrase() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.focus.done {
		return d.focus.phrase
	}
	return FocusFallback
}

// focusBindingIn finds the binding of exactly "select-pane -L" in "list-keys"
// output. A line looks like
//
//	bind-key    -T prefix       Left    select-pane -L
//
// optionally with -r after bind-key. A key with no prefix (table root) is
// preferred, since it is the shorter one to press.
func focusBindingIn(out string) (table, key string, found bool) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 6 || f[0] != "bind-key" {
			continue
		}
		i := 1
		for i < len(f) && f[i] != "-T" {
			i++
		}
		// f[i] is -T, f[i+1] the table, f[i+2] the key, the rest the command.
		if i+3 >= len(f) {
			continue
		}
		rest := f[i+3:]
		if len(rest) != 2 || rest[0] != "select-pane" || rest[1] != "-L" {
			continue
		}
		t := f[i+1]
		if t == "root" {
			return t, f[i+2], true
		}
		if t == "prefix" && !found {
			table, key, found = t, f[i+2], true
		}
	}
	return table, key, found
}
