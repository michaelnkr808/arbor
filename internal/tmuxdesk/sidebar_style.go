package tmuxdesk

import (
	"context"
)

// The border colours (kitty theme meld). The idea in plain words: while an
// agent is shown, the lines and labels tmux draws around the panes in Arbor's
// window take their colours from Arbor's palette (quiet for every line, the
// accent for the label), so they belong to the same look
// as the list instead of showing whatever the owner's tmux config picked.
// Everything is set on Arbor's own window and panes only; what the window had
// before is written down in window options and given back with the border
// status (restoreBorderCmds).

// BorderLook is the two colours the border uses, as tmux colour text
// ("#rrggbb", "colourN" or "default").
type BorderLook struct {
	Line   string // every border line, active or not, only
	Accent string // the label text while the agent's pane is active
}

// accentOption is a window option on Arbor's window that holds the accent, so
// the border formats can name it and a theme change only rewrites this one.
const accentOption = "@arbor-accent"

// styleOptions pairs each window style option with the window option that
// remembers its old value.
var styleOptions = []struct{ opt, prev string }{
	{"pane-border-style", "@arbor-bstyle-prev"},
	{"pane-active-border-style", "@arbor-astyle-prev"},
}

// SetBorderLook sets the colours the borders take. When an agent is shown now,
// the borders are restyled at once (the label reads the accent from a window
// option, so it follows too). A look with an empty colour is ignored.
func (s *Sidebar) SetBorderLook(ctx context.Context, look BorderLook) error {
	if look.Line == "" || look.Accent == "" {
		return nil
	}
	l := look
	s.Desk.look.Store(&l)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return nil
	}
	cmds := s.Desk.styleCmds(ctx, s.shown.ArborWindow)
	if len(cmds) == 0 {
		return nil
	}
	_, err := s.Desk.tmux(ctx, s.Desk.Timeout, joinChain(cmds[0], cmds[1:])...)
	return err
}

// current is the look in use, and whether there is one.
func (d *Desk) current() (BorderLook, bool) {
	l := d.look.Load()
	if l == nil || l.Line == "" || l.Accent == "" {
		return BorderLook{}, false
	}
	return *l, true
}

// labelFormat is the border format of the shown pane: its label, in the accent
// when that pane is the active one and in the terminal's own colour, dimmed, when Arbor's pane is (the quiet line colour is too dark to read; "default" would inherit that line colour, so it is "terminal", and the comma is escaped because it sits inside a #{?...} branch).
// The border lines themselves are one colour for both states (styleCmds), so
// tmux's habit of colouring half of a shared border for the active pane can't
// leave a line unjoined at a corner; the label alone shows where focus is.
func (d *Desk) labelFormat() string {
	if _, ok := d.current(); ok {
		return "#{?pane_active,#[fg=#{" + accentOption + "}],#[fg=terminal#,dim]}#{" + labelOption + "}"
	}
	return "#{" + labelOption + "}"
}

// arborFormat is the border format of Arbor's own pane: blank, because the
// list's own box title already names Arbor just below it (task "look").
func (d *Desk) arborFormat() string { return "" }

// unquote takes the quotes off a value tmux printed in quotes.
func unquote(v string) string {
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		return v[1 : len(v)-1]
	}
	return v
}

// styleCmds is the tmux commands that give Arbor's window the border styles
// of the look, each a separate command (the caller joins them with ";"), and
// none when there is no look. The window's own old values are written down
// first, once ("-" for not set).
func (d *Desk) styleCmds(ctx context.Context, window string) [][]string {
	l, ok := d.current()
	if !ok || !windowIDPattern.MatchString(window) {
		return nil
	}
	var cmds [][]string
	for _, so := range styleOptions {
		if _, saved := d.windowOwn(ctx, window, so.prev); saved {
			continue
		}
		prev := "-"
		if v, ok := d.windowOwn(ctx, window, so.opt); ok && v != "" {
			prev = unquote(v)
		}
		cmds = append(cmds, []string{"set-option", "-w", "-t", window, so.prev, prev})
	}
	return append(cmds,
		[]string{"set-option", "-w", "-t", window, accentOption, l.Accent},
		[]string{"set-option", "-w", "-t", window, "pane-border-style", "fg=" + l.Line},
		[]string{"set-option", "-w", "-t", window, "pane-active-border-style", "fg=" + l.Line},
	)
}

// styleRestoreCmds gives the window its own border styles back and forgets the
// notes (none when nothing was written down).
func (d *Desk) styleRestoreCmds(ctx context.Context, window string) [][]string {
	var cmds [][]string
	for _, so := range styleOptions {
		prev, ok := d.windowOwn(ctx, window, so.prev)
		if !ok {
			continue
		}
		prev = unquote(prev)
		if prev == "-" || prev == "" {
			cmds = append(cmds, []string{"set-option", "-w", "-u", "-t", window, so.opt})
		} else {
			cmds = append(cmds, []string{"set-option", "-w", "-t", window, so.opt, prev})
		}
		cmds = append(cmds, []string{"set-option", "-w", "-u", "-t", window, so.prev})
	}
	if len(cmds) > 0 {
		cmds = append(cmds, []string{"set-option", "-w", "-u", "-t", window, accentOption})
	}
	return cmds
}
