package tmuxdesk

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// This file lets the one screen give a panel room.
//
// The idea in plain words: while an agent is shown beside Arbor, Arbor's own
// pane is only a third of the window, too narrow to read a fold summary or a
// diff. While such a panel is open, Arbor makes its own pane about 60% of the
// window wide, and when the panel closes it puts the width back.
//
// It runs one command, "resize-pane -x", on Arbor's own pane (the id tmux gave
// Arbor in $TMUX_PANE), so it can only change the window Arbor is in. It adds
// no key binding and sets no option.

// widenPercent is how much of the window's width Arbor's pane gets.
const widenPercent = 60

// widened remembers the width Arbor's pane had before Widen.
type widened struct {
	Pane   string
	Width  int // the column count it had
	Window int // the window's width then, to restore the same share after a terminal resize
}

// sizedFrom remembers the width Arbor's pane had before the first Size for the
// pane that is shown, so RestoreSize can give it back.
type sizedFrom struct {
	Shown string // the shown pane Size was made for
	widened
}

// Widen makes Arbor's own pane about 60% of its window's width. It does
// nothing when no agent is shown (Arbor already has the whole window) or when
// the pane is already that wide. A second call while widened does nothing.
func (s *Sidebar) Widen(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil || s.wide != nil {
		return nil
	}
	d := s.Desk
	own := d.Getenv("TMUX_PANE")
	if !d.InTmux() || !paneIDPattern.MatchString(own) {
		return ErrNotInTmux
	}
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", own, "#{pane_id}\t#{pane_width}\t#{window_width}")
	if err != nil {
		return err
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) != 3 || f[0] != own {
		return errors.New("can't read Arbor's pane width")
	}
	width, err1 := strconv.Atoi(f[1])
	window, err2 := strconv.Atoi(f[2])
	if err1 != nil || err2 != nil || width <= 0 || window <= 0 {
		return errors.New("can't read Arbor's pane width")
	}
	want := window * widenPercent / 100
	if want <= width {
		return nil
	}
	if err := s.resizeOwn(ctx, own, want); err != nil {
		return err
	}
	s.wide = &widened{Pane: own, Width: width, Window: window}
	return nil
}

// minAgentCols is the room left for the agent when Arbor's pane is sized.
const minAgentCols = 24

// listShare is the list's share of the window, asked for by the caller before
// an agent is shown (SetShare). percent 0 means not known.
type listShare struct{ percent, minCols int }

// SetShare tells the Sidebar how wide Arbor's pane will be while an agent is
// shown (the same numbers Size gets), so that showing an agent can open the
// split at that width at once. Without it the split opens at 60% for the agent
// and Size has to resize Arbor's pane afterwards: two size changes, two
// redraws, and a flicker. It runs no tmux command.
func (s *Sidebar) SetShare(percent, minCols int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.share = listShare{percent: percent, minCols: minCols}
}

// listWidth is the width Size gives Arbor's pane in a window window columns
// wide: percent of it, at least minCols, always leaving the agent minAgentCols.
// 0 means "no width can be made" (a window too narrow).
func listWidth(window, percent, minCols int) int {
	want := max(minCols, window*percent/100)
	want = min(want, window-minAgentCols)
	return max(want, 0)
}

// paneWidths reads the width of a pane and of its window.
func (d *Desk) paneWidths(ctx context.Context, pane string) (width, window int, err error) {
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane, "#{pane_id}\t#{pane_width}\t#{window_width}")
	if err != nil {
		return 0, 0, err
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) != 3 || f[0] != pane {
		return 0, 0, errors.New("can't read Arbor's pane width")
	}
	width, err1 := strconv.Atoi(f[1])
	window, err2 := strconv.Atoi(f[2])
	if err1 != nil || err2 != nil || width <= 0 || window <= 0 {
		return 0, 0, errors.New("can't read Arbor's pane width")
	}
	return width, window, nil
}

// openingSize is the size of the split that shows an agent, as tmux's
// "-l" wants it: the agent's columns, so that Arbor's pane ends at the share
// SetShare gave (what Size would pick), and tmux has nothing left to resize.
//
// The agent's columns come from Arbor's own pane width, not the window's: the
// share is of the whole window, but the split only has the pane to cut from.
// With other panes in the window (a second pane beside Arbor) the pane is
// narrower than the window, and the old rule of giving up there made tmux
// split at 60% and Size resize again: two resizes, and the second one is
// the one tmux holds back from Arbor's pty for a quarter of a second.
//
// It gives "60%" (the old split) when no share is known, when the share does
// not fit in the pane (it wants more than the pane has, or leaves the agent
// less than minAgentCols) or when the widths can't be read. In a window with
// other panes Size then leaves the width alone (see Size). from is what Size
// would have remembered for RestoreSize, nil with "60%". The caller holds s.mu.
func (s *Sidebar) openingSize(ctx context.Context, own, agent string) (size string, from *sizedFrom) {
	if s.share.percent <= 0 {
		return sidebarSize, nil
	}
	width, window, err := s.Desk.paneWidths(ctx, own)
	if err != nil {
		return sidebarSize, nil
	}
	cols, ok := agentCols(width, window, s.share.percent, s.share.minCols)
	if !ok {
		return sidebarSize, nil
	}
	return strconv.Itoa(cols), &sizedFrom{Shown: agent, widened: widened{Pane: own, Width: width, Window: window}}
}

// agentCols is the column count the agent's split gets so that Arbor's pane,
// width columns wide in a window of window columns, ends at the list's share
// (what Size would pick). ok is false when the share does not fit: it wants
// the whole pane or more, or it leaves the agent less than minAgentCols.
func agentCols(width, window, percent, minCols int) (cols int, ok bool) {
	want := listWidth(window, percent, minCols)
	// The divider between the two panes takes one column. listWidth counts it
	// as the agent's (the agent gets window-want columns less the divider), so
	// the agent needs minAgentCols-1 columns of its own.
	cols = width - want - 1
	if want < 1 || want >= width || cols < minAgentCols-1 {
		return 0, false
	}
	return cols, true
}

// paneBox is where a pane sits: its left column and top row in the window, its
// size, and the window's width.
type paneBox struct{ left, top, width, height, window int }

// paneGeom reads a pane's box.
func (d *Desk) paneGeom(ctx context.Context, pane string) (paneBox, error) {
	out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", pane,
		"#{pane_id}\t#{pane_left}\t#{pane_top}\t#{pane_width}\t#{pane_height}\t#{window_width}")
	if err != nil {
		return paneBox{}, err
	}
	f := strings.Split(strings.TrimRight(out, "\n"), "\t")
	if len(f) != 6 || f[0] != pane {
		return paneBox{}, errors.New("can't read a pane's place")
	}
	var n [5]int
	for i := range n {
		v, err := strconv.Atoi(f[i+1])
		if err != nil || v < 0 {
			return paneBox{}, errors.New("can't read a pane's place")
		}
		n[i] = v
	}
	if n[2] <= 0 || n[3] <= 0 || n[4] <= 0 {
		return paneBox{}, errors.New("can't read a pane's place")
	}
	return paneBox{left: n[0], top: n[1], width: n[2], height: n[3], window: n[4]}, nil
}

// Size makes Arbor's own pane percent of its window's width (at least minCols,
// and always leaving the agent minAgentCols). It does nothing when no agent is
// shown (Arbor has the whole window then), while Widen has the pane wide for a
// panel (Restore puts back the share that was read before), or when Arbor's
// window holds other panes besides Arbor and the shown pane: resizing Arbor's
// pane there would move the other panes' edges too, and the split that opened
// the agent already gave the list its share when it could (openingSize). One
// command, "resize-pane -x" on Arbor's own pane: no key binding, no option.
func (s *Sidebar) Size(ctx context.Context, percent, minCols int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shown == nil || s.wide != nil || s.shown.ArborPanes > 1 {
		return nil
	}
	d := s.Desk
	own := d.Getenv("TMUX_PANE")
	if !d.InTmux() || !paneIDPattern.MatchString(own) {
		return ErrNotInTmux
	}
	width, window, err := d.paneWidths(ctx, own)
	if err != nil {
		return err
	}
	if s.sized == nil || s.sized.Shown != s.shown.PaneID {
		s.sized = &sizedFrom{Shown: s.shown.PaneID, widened: widened{Pane: own, Width: width, Window: window}}
	}
	want := listWidth(window, percent, minCols)
	if want < 1 || want == width {
		return nil
	}
	return s.resizeOwn(ctx, own, want)
}

// resizeOwn resizes Arbor's own pane to cols and reads the size it really got
// (width and height) in the same tmux call, for TakeOwnSize: tmux can hold a
// pane at another width than asked for (a neighbour's minimum). The caller
// holds s.mu.
func (s *Sidebar) resizeOwn(ctx context.Context, own string, cols int) error {
	d := s.Desk
	args := append([]string{"resize-pane", "-t", own, "-x", strconv.Itoa(cols), ";"}, sizeProbe(own)...)
	out, err := d.tmux(ctx, d.Timeout, args...)
	if err == nil {
		if w, h, _, ok := parseSizeProbe(out); ok {
			s.noteOwn(w, h)
		}
	}
	return err
}

// sizeTag starts the line that carries Arbor's pane size in a tmux answer.
const sizeTag = "arbor-size "

// sizeProbe is the tmux command that reads Arbor's own pane's size. It rides
// at the end of every call that changes Arbor's layout: tmux applies a layout
// change at once but tells the pane's program (Arbor) about it late, up to a
// quarter of a second when the pane was resized just before, and what the
// program is told in the meantime is the old size. Reading the size in the same
// call gives Arbor the number it is about to be told.
func sizeProbe(own string) []string {
	return []string{"display-message", "-p", "-t", own, sizeTag + "#{pane_width} #{pane_height}"}
}

// parseSizeProbe finds the size line of a tmux answer and returns the answer
// without it (the other commands' output, such as the id of a new pane).
func parseSizeProbe(out string) (w, h int, rest string, ok bool) {
	var keep []string
	for _, line := range strings.Split(out, "\n") {
		if f, found := strings.CutPrefix(strings.TrimSpace(line), sizeTag); found && !ok {
			wt, ht, two := strings.Cut(f, " ")
			w1, e1 := strconv.Atoi(wt)
			h1, e2 := strconv.Atoi(ht)
			if two && e1 == nil && e2 == nil && w1 > 0 && h1 > 0 {
				w, h, ok = w1, h1, true
				continue
			}
		}
		keep = append(keep, line)
	}
	return w, h, strings.Join(keep, "\n"), ok
}

// noteOwn remembers the size Arbor's pane has after a layout change, for
// TakeOwnSize. The caller holds s.mu.
func (s *Sidebar) noteOwn(w, h int) {
	s.ownW, s.ownH, s.ownNew = w, h, true
}

// readOwn reads Arbor's own pane's size with one call of its own, for the
// layout changes that could not carry the read in their own call. The caller
// holds s.mu.
func (s *Sidebar) readOwn(ctx context.Context) {
	d := s.Desk
	own := d.Getenv("TMUX_PANE")
	if !d.InTmux() || !paneIDPattern.MatchString(own) {
		return
	}
	if out, err := d.tmux(ctx, d.Timeout, sizeProbe(own)...); err == nil {
		if w, h, _, ok := parseSizeProbe(out); ok {
			s.noteOwn(w, h)
		}
	}
}

// TakeOwnSize is the size (columns and rows) Arbor's own pane had right after
// the last layout change Arbor made to it (showing an agent, switching, putting
// back, Size, Widen, Restore), read from tmux in the same call as the change.
// ok is false when there is nothing new since the last call. Arbor learns of a
// pane resize by a signal that tmux holds back for about a quarter of a second
// when the pane was resized a moment before, and what the program reads then is
// the old size; so Arbor takes the size from here, draws at it at once, and
// does not believe a different size for a moment (app/onescreen_panel.go).
func (s *Sidebar) TakeOwnSize() (w, h int, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ownNew {
		return 0, 0, false
	}
	s.ownNew = false
	return s.ownW, s.ownH, true
}

// Restore gives Arbor's pane the width it had before Widen. It does nothing
// when Widen did not change it. The memory is dropped even when the resize
// fails, so one failure is not retried on every key.
func (s *Sidebar) Restore(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restoreLocked(ctx)
}

func (s *Sidebar) restoreLocked(ctx context.Context) error {
	w := s.wide
	if w == nil {
		return nil
	}
	s.wide = nil
	// Back to the share of the window Arbor had, read now: the terminal may
	// have been resized while the pane was wide. When the window can't be read
	// the old column count is the best that is known.
	cols := w.Width
	d := s.Desk
	if out, err := d.tmux(ctx, d.Timeout, "display-message", "-p", "-t", w.Pane, "#{pane_id}\t#{window_width}"); err == nil {
		if f := strings.Split(strings.TrimRight(out, "\n"), "\t"); len(f) == 2 && f[0] == w.Pane {
			if window, err := strconv.Atoi(f[1]); err == nil && window > 0 && w.Window > 0 {
				cols = max(1, (w.Width*window+w.Window/2)/w.Window) // the same share, rounded
			}
		}
	}
	return s.resizeOwn(ctx, w.Pane, cols)
}

// RestoreSize undoes Size: Arbor's pane gets the share of the window it had
// before the list's share was asked for, and a panel's widening is given back
// first. It does nothing when no agent is shown (Arbor has the whole window
// then) or when Size never changed the pane. Used when the one screen is
// turned off while an agent is shown.
func (s *Sidebar) RestoreSize(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.restoreLocked(ctx)
	z := s.sized
	s.sized = nil
	if z == nil || s.shown == nil || z.Shown != s.shown.PaneID {
		return err
	}
	s.wide = &z.widened
	if err2 := s.restoreLocked(ctx); err == nil {
		err = err2
	}
	return err
}

// Widened reports whether Widen changed Arbor's pane and Restore has not yet
// given the width back.
func (s *Sidebar) Widened() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wide != nil
}
