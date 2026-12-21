package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSearchForgetsWordsAndResultsWhenThePageCloses(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	if len(m.search.hits) == 0 {
		t.Fatal("the search found nothing to forget")
	}
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Fatalf("Esc left %q open", m.one.overlay.name())
	}
	if len(m.search.hits) != 0 || len(m.search.query) != 0 || m.search.ran != "" || m.search.agents != nil || m.search.sel != "" {
		t.Errorf("the closed page still holds what it read: %d hits, words %q, ran %q, %d agents, sel %q",
			len(m.search.hits), string(m.search.query), m.search.ran, len(m.search.agents), m.search.sel)
	}
}

func TestSearchWhileHeldElsewhereLetsThroughOnlyWhatThePageNeeds(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	m.hold.elsewhere = true
	defer func() { m.hold.elsewhere = false }()
	key := func(k string) tea.KeyMsg {
		switch k {
		case "enter":
			return tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			return tea.KeyMsg{Type: tea.KeyEsc}
		case "down":
			return tea.KeyMsg{Type: tea.KeyDown}
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	for _, k := range []string{"j", "k", "down", "g", "G", "enter", "esc", "/", "?"} {
		if m.heldKeyRefused(key(k)) {
			t.Errorf("%q on the results was refused while the project is held elsewhere", k)
		}
	}
	for _, k := range []string{",", "d", "x"} {
		m.notice = ""
		if !m.heldKeyRefused(key(k)) || !strings.Contains(m.notice, "did nothing") {
			t.Errorf("%q on the results got through while the project is held elsewhere (notice %q)", k, m.notice)
		}
	}
	m.search.typing = true
	for _, k := range []string{",", "d", "x", "W"} {
		if m.heldKeyRefused(key(k)) {
			t.Errorf("%q while typing the words was refused while the project is held elsewhere", k)
		}
	}
}
