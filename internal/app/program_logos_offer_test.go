package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func logoPeeked(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("no look")
	}
	msg, ok := cmd().(logoLookMsg)
	if !ok {
		t.Fatal("not a look")
	}
	m.Update(msg)
}

func lettersModel(t *testing.T, p *logoPane, marks string) *Model {
	t.Helper()
	m, _ := logoPaneModel(t, p)
	m.keys.Settings.ProgramMarks = marks
	m.theme.logos.looking = false
	if back := m.logoResume(); back != nil {
		back()
	}
	p.calls = nil
	return m
}

func TestAfterARestartWithLettersTheRowOffersLogosAndOnePressShowsThem(t *testing.T) {
	for _, global := range []string{"off", "on"} {
		p := &logoPane{global: global, clients: []string{kittyOnArbor}}
		logoPaneTmux(t, p)
		m := settingsEnv(t).m
		m.saveSetting("Program marks", func(s *keys.Settings) { s.ProgramMarks = keys.ProgramMarksLetters })
		logoPaneShown(m)
		p.calls = nil
		logoPeeked(t, m, m.logoStart())
		if !ui.LogosCanShow() || ui.LogosReady() || ui.ProgramLogosOn() || len(p.calls) != 0 {
			t.Fatalf("%s: offered %v, ready %v, on %v, calls %q", global, ui.LogosCanShow(), ui.LogosReady(), ui.ProgramLogosOn(), p.calls)
		}
		if m.theme.logos.looking || m.logoNext() != nil {
			t.Errorf("%s: the look goes on while the setting is letters", global)
		}
		onRow(m, settingsview.RowProgramMarks)
		press(m, "enter")
		if got := m.keys.SettingValue(settingsview.RowProgramMarks); got != keys.ProgramMarksLogos {
			t.Fatalf("%s: one press gave %q", global, got)
		}
		if global == "off" {
			logoShows(t, m, logoOpens(t, m))
		} else {
			logoRound(t, m)
		}
		if !ui.ProgramLogosOn() || !ui.LogosReady() {
			t.Errorf("%s: the logos do not show", global)
		}
	}
}

func TestLogosAreNotOfferedWhereTheyCantShow(t *testing.T) {
	for name, p := range map[string]*logoPane{
		"not kitty":         {global: "off", clients: []string{plainOnArbor}},
		"off by hand":       {global: "off", own: "off", clients: []string{kittyOnArbor}},
		"unknown to tmux":   {unknown: true, clients: []string{kittyOnArbor}},
		"kitty and another": {global: "on", clients: []string{kittyOnArbor, plainOnArbor}},
	} {
		m := lettersModel(t, p, keys.ProgramMarksSymbols)
		ui.OfferLogos()
		logoPeeked(t, m, m.logoStart())
		if ui.LogosCanShow() || len(p.calls) != 0 || strings.Contains(m.startNotice, "passthrough") {
			t.Errorf("%s: offered %v, calls %q, notice %q", name, ui.LogosCanShow(), p.calls, m.startNotice)
		}
	}
}

func TestWithoutLogosTheLookRunsOnlyAtASizeChangeAndWhenSettingsOpens(t *testing.T) {
	p := &logoPane{global: "off", clients: []string{plainOnArbor}}
	m := lettersModel(t, p, keys.ProgramMarksLetters)
	logoPeeked(t, m, m.logoStart())
	for range 3 {
		if m.logoResume() != nil {
			t.Fatal("a look without a reason")
		}
	}
	p.clients = []string{kittyOnArbor}
	logoPeeked(t, m, m.logoSizeKick(tea.WindowSizeMsg{Width: 120, Height: 30}))
	if !ui.LogosCanShow() {
		t.Error("a kitty that attached is not seen")
	}
	p.clients = []string{plainOnArbor}
	m.showView(common.ViewSettings)
	logoPeeked(t, m, m.logoResume())
	if ui.LogosCanShow() {
		t.Error("opening Settings did not look again")
	}
	if m.logoResume() != nil {
		t.Error("an open Settings page keeps looking")
	}
}
