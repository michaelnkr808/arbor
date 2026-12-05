package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

// oneClock is a clock that moves 200 ms every time it is read, so a panel that
// was drawn has been on screen long enough by the time the next key is judged.
type oneClock struct {
	t    time.Time
	step time.Duration
}

func (c *oneClock) now() time.Time { c.t = c.t.Add(c.step); return c.t }

func autoClock(m *Model) {
	m.one.now = (&oneClock{t: time.Unix(1_700_000_000, 0), step: 200 * time.Millisecond}).now
}

// scrollToEnd scrolls the panel down with Shift+Down, drawing between keys,
// until none of it is cut off.
func scrollToEnd(t *testing.T, m *Model) {
	t.Helper()
	for i := 0; i < 300; i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
		m.View()
		if !m.one.cut {
			return
		}
	}
	t.Fatal("the panel never scrolled to its end")
}

// A pane taller than the panel scrolls with Shift+Up/Down, and a confirming
// key is refused (with a notice) until all of the pane has been on screen.
func TestOneScreenShipPaneMustBeReadToItsEndBeforeAConfirmingKey(t *testing.T) {
	for _, height := range []int{14, 7} {
		s := newFoldScene(t, false, false, false)
		s.m.Update(tea.WindowSizeMsg{Width: 100, Height: height})
		s.m.View()
		s.key("P")
		if !s.m.tv.AgentFoldOpen() {
			t.Fatalf("height %d: P did not open the ship pane; notice %q", height, s.m.notice)
		}
		top := screenOf(s.m)
		if !s.m.one.cut {
			t.Fatalf("height %d: the ship pane should be taller than the panel:\n%s", height, top)
		}
		s.key("n") // a confirming key while lines are cut off
		if !s.m.tv.AgentFoldOpen() || !strings.Contains(s.m.notice, "Scroll down") {
			t.Errorf("height %d: n was accepted with the pane cut off (notice %q)", height, s.m.notice)
		}
		s.m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
		if after := screenOf(s.m); after == top {
			t.Errorf("height %d: Shift+Down did not scroll the panel", height)
		}
		scrollToEnd(t, s.m)
		if height >= 14 && !strings.Contains(screenOf(s.m), "n cancels") {
			t.Errorf("height %d: the confirm line is not on screen at the end:\n%s", height, screenOf(s.m))
		}
		s.key("n")
		if s.m.tv.AgentFoldOpen() {
			t.Errorf("height %d: n after reading to the end did not cancel", height)
		}
	}
}

// w, View, n back to back with no time passing: the pause pane came up
// from the user's own w, so its n is taken at once (a key aimed at what the
// user just opened is never lost).
func TestOneScreenPanelTheUserOpenedTakesAKeyAtOnce(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	now := time.Unix(1_700_000_000, 0)
	s.m.one.now = func() time.Time { return now } // time stands still
	s.m.View()
	s.key("w")
	if !s.m.tv.AgentFoldOpen() {
		t.Fatalf("w did not open the pause pane; notice %q", s.m.notice)
	}
	s.m.View() // the draw
	s.key("n") // right behind it
	if s.m.tv.AgentFoldOpen() {
		t.Fatalf("n right after the pane the user opened was dropped (notice %q)", s.m.notice)
	}
}

// The guard's own case: u, y to merge, and while the merge runs the user
// goes on with j and k on the list. The merge fails (the parent's folder has
// changes), and the pane turns into "Ask parent to merge?" by itself. A y
// typed the instant it is drawn (a double tap, or a y meant for the pane
// before) must not send the parent a merge request: it is held and the
// bottom line says so. 150 ms later y works.
func TestOneScreenQuestionThatCameUpByItselfWhileTypingHoldsAKeyAndSaysSo(t *testing.T) {
	s := newFoldScene(t, false, true, false)
	s.m.tv.Factory = func(string, string, string) (llm.Provider, error) {
		return &testkit.FakeProvider{Chunks: []string{"The child added b.txt."}}, nil
	}
	now := time.Unix(1_700_000_000, 0)
	s.m.one.now = func() time.Time { return now } // time stands still
	s.m.View()
	foldToMerge(s.m)
	if !s.m.tv.ConfirmOpen() || !strings.Contains(s.m.tv.ConfirmHint(), "Merge") {
		t.Fatalf("u did not ask to merge the child: hint %q, notice %q", s.m.tv.ConfirmHint(), s.m.notice)
	}
	s.m.View()
	now = now.Add(200 * time.Millisecond)                                                 // the question came from a model's summary, not a key: it is read first
	putFile(t, filepath.Join(s.parent.WorktreePath, "a.txt"), "changed, not committed\n") // the merge will be refused
	_, merge := s.m.Update(keyMsg("y"))
	s.m.View()
	for _, k := range []string{"j", "k"} { // the user goes on while it works
		s.m.Update(keyMsg(k))
		s.m.View()
	}
	feed(s.m, merge) // the merge's answer arrives: nobody pressed anything for this
	if !strings.Contains(s.m.tv.ConfirmHint(), "Ask ") {
		t.Fatalf("the failed merge did not ask to have the parent merge: hint %q, notice %q", s.m.tv.ConfirmHint(), s.m.notice)
	}
	s.m.View()
	s.key("y")
	if !s.m.tv.ConfirmOpen() || !strings.Contains(s.m.tv.ConfirmHint(), "Ask ") {
		t.Fatalf("a y the instant the question came up by itself answered it (hint %q, notice %q)", s.m.tv.ConfirmHint(), s.m.notice)
	}
	if s.m.notice != oneHoldNotice {
		t.Errorf("the refused y was dropped silently: notice %q", s.m.notice)
	}
	now = now.Add(200 * time.Millisecond)
	s.key("n")
	if s.m.tv.ConfirmOpen() {
		t.Errorf("n 200 ms after the question came up did not cancel it (notice %q)", s.m.notice)
	}
}

// Home as Arbor first draws it (opened by no key): a key typed the instant it
// is drawn is taken, since Home asks nothing.
func TestHomeFirstDrawTakesAKeyAtOnce(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 80, 24)
	now := time.Unix(1_800_000_000, 0)
	e.m.one.now = func() time.Time { return now } // time stands still
	e.m.openOverlay(ovHome)
	e.m.View()
	if e.m.one.overlay != ovHome || e.m.home.cursor != 0 {
		t.Fatalf("not on Home at its first row: overlay %q, cursor %d", e.m.one.overlay.name(), e.m.home.cursor)
	}
	press(e.m, "j")
	if e.m.home.cursor != 1 {
		t.Errorf("j the instant Home was drawn was dropped (cursor %d, notice %q)", e.m.home.cursor, e.m.notice)
	}
}
