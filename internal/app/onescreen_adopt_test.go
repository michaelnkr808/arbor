package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// These tests are about the stripes. tmux changes a pane's layout at once but
// holds the pty size and the resize signal back for a quarter of a second after
// an earlier resize of that pane, so Arbor is told the OLD size and draws a
// frame for it into a pane of another width. Arbor itself made the change and
// read the new size back in the same tmux call: for a third of a second it
// believes that, and asks the terminal for its size once when that is over.

// adoptSidebar is a stand-in live view that shows a pane and reads back the
// size Arbor's pane has after a layout change.
type adoptSidebar struct {
	stubSidebar
	size  [2]int // what the next layout change reads back
	ready bool   // a size is waiting for TakeOwnSize
	sized int
}

func (s *adoptSidebar) Origins() map[string]string { return map[string]string{"%9": "agent"} }
func (s *adoptSidebar) Size(context.Context, int, int) error {
	s.sized++
	s.ready = s.size != [2]int{}
	return nil
}
func (s *adoptSidebar) TakeOwnSize() (int, int, bool) {
	r := s.ready
	s.ready = false
	return s.size[0], s.size[1], r
}

// adoptClock is a clock a test moves by hand.
type adoptClock struct{ t time.Time }

func (c *adoptClock) now() time.Time { return c.t }

// adoptScene is a one screen with an agent shown, whose clock stands still.
func adoptScene(t *testing.T) (*keyScene, *adoptSidebar, *adoptClock) {
	t.Helper()
	sc := oneScene(t, 170, 52)
	clock := &adoptClock{t: time.Unix(1_700_000_000, 0)}
	sc.m.one.now = clock.now
	sb := &adoptSidebar{size: [2]int{59, 50}}
	sc.m.agents.UseLiveSidebar(sb)
	return sc, sb, clock
}

// runBatch runs a command and the commands inside a batch, returning every
// message that comes back within a short time (commands that wait on a timer
// are left behind).
func runBatch(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(100 * time.Millisecond):
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, runBatch(c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// sizeMsgs picks the WindowSizeMsgs out of what a command sends.
func sizeMsgs(cmd tea.Cmd) []tea.WindowSizeMsg {
	var out []tea.WindowSizeMsg
	for _, msg := range runBatch(cmd) {
		if ws, ok := msg.(tea.WindowSizeMsg); ok {
			out = append(out, ws)
		}
	}
	return out
}

// settleMsg is the timer message the latest adoption started: the timer itself
// is not waited for, the message is made by hand from the model's own counter.
func settleMsg(m *Model) oneSettleMsg { return oneSettleMsg{seq: m.one.size.seq} }

// When the terminal grows, tmux lays the window out and gives Arbor's pane
// some width; Arbor then sets the list's share. Arbor takes the size that call
// read back (the height too: the border row took one), draws at it at once and
// hands it to Bubbletea for the renderer.
func TestWindowResizeWithAnAgentShownDrawsAtTheSizeJustRead(t *testing.T) {
	sc, sb, _ := adoptScene(t)

	_, cmd := sc.m.Update(tea.WindowSizeMsg{Width: 73, Height: 51}) // tmux's own layout of the grown window
	if sb.sized != 1 {
		t.Fatalf("Size was called %d times, want once", sb.sized)
	}
	if sc.m.width != 59 || sc.m.height != 50 {
		t.Errorf("Arbor's size is %dx%d, want the 59x50 read back", sc.m.width, sc.m.height)
	}
	found := false
	for _, ws := range sizeMsgs(cmd) {
		if ws.Width == 59 && ws.Height == 50 {
			found = true
		}
	}
	if !found {
		t.Error("no WindowSizeMsg for the new size was handed to Bubbletea")
	}
}

// Every layout change Arbor makes is adopted the same way, not only Size's: an
// open, a put-back and a switch go through Toggle, and the size it read back
// reaches Arbor after the same update.
func TestAnySizeReadBackAfterAnUpdateIsAdopted(t *testing.T) {
	sc, sb, _ := adoptScene(t)
	sb.size, sb.ready = [2]int{66, 49}, true // an open's read-back, waiting
	_, cmd := sc.m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if sc.m.width != 66 || sc.m.height != 49 {
		t.Errorf("Arbor's size is %dx%d, want the 66x49 read back", sc.m.width, sc.m.height)
	}
	if got := sizeMsgs(cmd); len(got) != 1 || got[0].Width != 66 || got[0].Height != 49 {
		t.Errorf("sent sizes %v, want 66x49 once", got)
	}
	// nothing new: nothing is adopted or sent
	_, cmd = sc.m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if got := sizeMsgs(cmd); len(got) != 0 {
		t.Errorf("a size was sent although nothing changed: %v", got)
	}
}

// A real WindowSizeMsg that differs from the size Arbor was just given is the
// old size tmux held back: it is ignored, and the renderer, which took it
// already, is given the right size again.
func TestAStaleRealSizeAfterAnAdoptedOneIsIgnored(t *testing.T) {
	sc, _, _ := adoptScene(t)
	sc.m.Update(tea.WindowSizeMsg{Width: 73, Height: 51}) // adopts 59x50
	_, cmd := sc.m.Update(tea.WindowSizeMsg{Width: 170, Height: 52})
	if sc.m.width != 59 || sc.m.height != 50 {
		t.Fatalf("the stale size won: %dx%d, want 59x50", sc.m.width, sc.m.height)
	}
	if got := sizeMsgs(cmd); len(got) != 1 || got[0].Width != 59 || got[0].Height != 50 {
		t.Errorf("the renderer was not given the right size again: %v", got)
	}
	// the width alone being right is not enough: the height counts
	sc.m.Update(tea.WindowSizeMsg{Width: 59, Height: 52})
	if sc.m.height != 50 {
		t.Errorf("a message with the right width and the old height won: height %d", sc.m.height)
	}
	// the right size is accepted (it is the one the signal finally brings)
	sc.m.Update(tea.WindowSizeMsg{Width: 59, Height: 50})
	if sc.m.width != 59 || sc.m.height != 50 {
		t.Errorf("the right size was refused: %dx%d", sc.m.width, sc.m.height)
	}
}

// The size that is sent to Bubbletea for the renderer, and the message tmux's
// own signal brings later with the same numbers, change nothing and make no
// new Size call (a size that changed nothing is not a new window).
func TestTheSizeArborSentItselfComesBackAsNoChange(t *testing.T) {
	sc, sb, _ := adoptScene(t)
	sc.m.Update(tea.WindowSizeMsg{Width: 73, Height: 51})
	sized := sb.sized
	sb.size = [2]int{}
	sc.m.Update(tea.WindowSizeMsg{Width: 59, Height: 50})
	sc.m.Update(tea.WindowSizeMsg{Width: 59, Height: 50})
	if sb.sized != sized {
		t.Errorf("Size was asked for again by a size that changed nothing (%d calls)", sb.sized)
	}
}

// When the moment is over (the timer) the terminal is asked for its size once;
// what it says is believed.
func TestTheSettleAsksTheTerminalOnceAndThenARealSizeIsBelieved(t *testing.T) {
	sc, sb, clock := adoptScene(t)
	sc.m.Update(tea.WindowSizeMsg{Width: 73, Height: 51}) // adopts 59x50
	sb.size = [2]int{}
	seq := settleMsg(sc.m)

	clock.t = clock.t.Add(oneAuthFor)
	_, cmd := sc.m.Update(seq)
	msgs := runBatch(cmd)
	if len(msgs) != 1 || fmt.Sprintf("%T", msgs[0]) != "tea.windowSizeMsg" {
		t.Fatalf("the settle must ask the terminal for its size, got %#v", msgs)
	}
	// the same timer again does nothing
	if _, cmd := sc.m.Update(seq); cmd != nil {
		t.Error("a second settle asked again")
	}
	// now a real size is believed
	sc.m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if sc.m.width != 100 || sc.m.height != 40 {
		t.Errorf("the real size after the settle was refused: %dx%d", sc.m.width, sc.m.height)
	}
}

// An old timer does not end a newer moment.
func TestAnOldSettleTimerDoesNotEndANewerMoment(t *testing.T) {
	sc, sb, _ := adoptScene(t)
	sc.m.Update(tea.WindowSizeMsg{Width: 73, Height: 51}) // adopts 59x50
	old := settleMsg(sc.m)
	sb.size, sb.ready = [2]int{66, 49}, true
	sc.m.Update(tea.KeyMsg{Type: tea.KeyDown}) // adopts 66x49
	if _, cmd := sc.m.Update(old); cmd != nil {
		t.Error("an old timer asked the terminal")
	}
	sc.m.Update(tea.WindowSizeMsg{Width: 170, Height: 52})
	if sc.m.width != 66 || sc.m.height != 49 {
		t.Errorf("the newer size was given up: %dx%d", sc.m.width, sc.m.height)
	}
}

// After the moment a differing size is real even without the timer (the clock
// ran out first).
func TestARealSizeAfterTheMomentIsBelievedEvenBeforeTheTimer(t *testing.T) {
	sc, sb, clock := adoptScene(t)
	sc.m.Update(tea.WindowSizeMsg{Width: 73, Height: 51})
	sb.size = [2]int{}
	clock.t = clock.t.Add(oneAuthFor + time.Millisecond)
	sc.m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if sc.m.width != 100 {
		t.Errorf("width %d, want 100: the trusted size must lapse", sc.m.width)
	}
}

// Without a live view (or when nothing was read back) real sizes are believed
// at once, as before.
func TestWithoutAReadBackEveryRealSizeIsBelieved(t *testing.T) {
	sc := oneScene(t, 170, 52)
	sc.m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	sc.m.Update(tea.WindowSizeMsg{Width: 120, Height: 45})
	if sc.m.width != 120 || sc.m.height != 45 {
		t.Errorf("size %dx%d, want 120x45", sc.m.width, sc.m.height)
	}
}
