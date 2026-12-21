package tmuxdesk

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Focus moves tmux's keyboard focus into the pane shown beside Arbor (the
// swapped agent pane), so typing goes straight to it. It only ever selects a
// pane that is in Arbor's own window and is the one Arbor showed.
func (s *Sidebar) Focus(ctx context.Context) error {
	d := s.Desk
	if !d.InTmux() {
		return ErrNotInTmux
	}
	own := d.Getenv("TMUX_PANE")
	if !paneIDPattern.MatchString(own) {
		return errors.New("Arbor can't tell which tmux pane it is in")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil {
		return errors.New("nothing is shown beside Arbor")
	}
	pane := s.shown.PaneID
	ownFacts, err := d.readPane(ctx, own)
	if err != nil {
		return err
	}
	facts, err := d.readPane(ctx, pane)
	if err != nil {
		return err
	}
	if facts.WindowID != ownFacts.WindowID {
		return fmt.Errorf("pane %s is not beside Arbor", pane)
	}
	_, err = d.tmux(ctx, d.Timeout, "select-pane", "-t", pane)
	return err
}

func (s *Sidebar) ArborHasKeys(ctx context.Context) (bool, error) {
	d := s.Desk
	if !d.InTmux() {
		return false, ErrNotInTmux
	}
	own := d.Getenv("TMUX_PANE")
	if !paneIDPattern.MatchString(own) {
		return false, errors.New("Arbor can't tell which tmux pane it is in")
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", own, "#{pane_id}\t#{pane_active}")
	if err != nil {
		return false, err
	}
	id, active, _ := strings.Cut(strings.TrimRight(out, "\n"), "\t")
	if id != own {
		return false, errors.New("can't find pane " + own)
	}
	return active == "1", nil
}
