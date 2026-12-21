package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

func TestSearchBoxTakesABracketedPasteWhole(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	m.letterHold = true
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("lantern\ndesign\tnow"), Paste: true})
	m.View()
	if got := string(m.search.query); got != "lantern design now" {
		t.Errorf("the pasted words in the box: %q (notice %q)", got, m.notice)
	}
	if m.one.overlay != ovSearch || !m.search.typing {
		t.Errorf("the paste acted as keys: overlay %q, typing %v", m.one.overlay.name(), m.search.typing)
	}
	if strings.Contains(m.notice, "not taken") {
		t.Errorf("the paste was refused: %q", m.notice)
	}
}

func TestSearchBoxTakesABurstOfKeysWhole(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	m.letterHold = true
	upd(m, burst("lantern"))
	upd(m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	upd(m, burst("dx,q"))
	m.View()
	if got := string(m.search.query); got != "lantern dx,q" {
		t.Errorf("the burst in the box: %q (notice %q)", got, m.notice)
	}
	if m.one.overlay != ovSearch || m.view == common.ViewSettings {
		t.Errorf("the burst acted as keys: overlay %q, view %v", m.one.overlay.name(), m.view)
	}
}

func TestSearchResultsStillCheckABurst(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	openSearch(t, m)
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	m.letterHold = true
	sel := m.search.sel
	for _, keys := range []string{"jjx", "j,", "jd"} {
		upd(m, burst(keys))
		m.View()
		if m.search.sel != sel || m.one.overlay != ovSearch || m.view == common.ViewSettings || m.search.typing {
			t.Errorf("the burst %q acted on the results: sel %q (was %q), overlay %q, view %v", keys, m.search.sel, sel, m.one.overlay.name(), m.view)
		}
		if !strings.Contains(m.notice, "keys arrived at once") {
			t.Errorf("the burst %q was not refused: %q", keys, m.notice)
		}
		m.burstGroup.refuseUntil = m.burstGroup.refuseUntil.AddDate(-1, 0, 0)
	}
}
