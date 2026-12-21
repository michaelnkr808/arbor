package app

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func searchClock(m *Model) *time.Time {
	now := time.Now()
	m.one.now = func() time.Time { return now }
	return &now
}

func TestSearchDropsTheBurstAfterEnterLeavesTheBox(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	searchClock(m)
	m.letterHold = true
	upd(m, burst("lantern"))
	upd(m, tea.KeyMsg{Type: tea.KeyEnter})
	upd(m, burst(":"))
	m.View()
	if m.line.open() {
		t.Errorf("a key that came with the paste after Enter opened the command line (notice %q)", m.notice)
	}
	if m.one.overlay != ovSearch || !strings.Contains(m.notice, "left the search box") {
		t.Errorf("overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
}

func TestSearchDropsTheBurstAfterTabLeavesTheBox(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	if len(m.search.hits) < 2 {
		t.Fatalf("hits %d", len(m.search.hits))
	}
	press(m, "/")
	searchClock(m)
	m.letterHold = true
	sel := m.search.sel
	upd(m, burst("ab"))
	upd(m, tea.KeyMsg{Type: tea.KeyTab})
	upd(m, burst("j"))
	upd(m, tea.KeyMsg{Type: tea.KeyEnter})
	m.View()
	if m.one.overlay != ovSearch || m.search.sel != sel {
		t.Errorf("keys behind the Tab acted on the results: overlay %q, sel %q (was %q)", m.one.overlay.name(), m.search.sel, sel)
	}
	if !strings.Contains(m.notice, "left the search box") {
		t.Errorf("notice %q", m.notice)
	}
}

func TestSearchKeysTypedLaterStillAct(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	now := searchClock(m)
	m.letterHold = true
	upd(m, burst("lantern"))
	settleSearch(t, m, func() tea.Cmd { _, c := upd(m, tea.KeyMsg{Type: tea.KeyEnter}); return c }())
	time.Sleep(3 * burstGap)
	*now = now.Add(time.Second)
	sel := m.search.sel
	upd(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.search.sel == sel {
		t.Errorf("a key pressed well after the paste was dropped (notice %q)", m.notice)
	}
}
