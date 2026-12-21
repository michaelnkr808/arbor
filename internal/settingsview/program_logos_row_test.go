package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func logosReadyForTest(t *testing.T) {
	t.Helper()
	if !ui.HasProgramLogos() {
		for _, k := range programs.All() {
			ui.AddProgramLogo(k.ID, []byte(k.ID+" picture"))
		}
	}
	ui.SetLogosReady(true)
	t.Cleanup(func() {
		ui.SetLogosReady(false)
		ui.SetLogoNote("")
	})
}

func TestWhereLogosShowTheMarksRowCyclesLogosSymbolsLetters(t *testing.T) {
	logosReadyForTest(t)
	s, h := themeState(t)
	s.HandleKey(h, press("j"))
	if r, _ := s.page.row(); r != RowProgramMarks {
		t.Fatalf("cursor is on %v, want Program marks", r)
	}
	if got := s.SettingValue(RowProgramMarks); got != keys.ProgramMarksLogos {
		t.Fatalf("the default where logos show is %q", got)
	}
	for _, want := range []string{keys.ProgramMarksSymbols, keys.ProgramMarksLetters, keys.ProgramMarksLogos, keys.ProgramMarksSymbols} {
		s.HandleKey(h, press(" "))
		if got := s.SettingValue(RowProgramMarks); got != want {
			t.Fatalf("after a press: %q, want %q", got, want)
		}
		saved, _ := keys.LoadSettings(s.SettingsPath)
		if saved.ProgramMarks != want {
			t.Errorf("saved %q, want %q", saved.ProgramMarks, want)
		}
	}
	d := s.settingRowDetail()
	if !strings.Contains(d.Keys, "logos, symbols and letters") || !strings.Contains(d.Explain, "allow-passthrough") {
		t.Errorf("detail %+v", d)
	}
}

func TestWithoutLogosTheSavedLogosChoiceShowsSymbols(t *testing.T) {
	s, h := themeState(t)
	s.HandleKey(h, press("j"))
	if !s.SaveSetting(h, "Program marks", func(st *keys.Settings) { st.ProgramMarks = keys.ProgramMarksLogos }) {
		t.Fatal("not saved")
	}
	if got := s.SettingValue(RowProgramMarks); got != keys.ProgramMarksSymbols {
		t.Errorf("shown %q", got)
	}
	s.HandleKey(h, press(" "))
	if got := s.SettingValue(RowProgramMarks); got != keys.ProgramMarksLetters {
		t.Errorf("after a press: %q", got)
	}
	s.HandleKey(h, press(" "))
	if got := s.SettingValue(RowProgramMarks); got != keys.ProgramMarksSymbols {
		t.Errorf("after a second press: %q (logos can't show here)", got)
	}
	if d := s.settingRowDetail(); strings.Contains(d.Keys, "logos") || strings.Contains(d.Explain, "logo") {
		t.Errorf("logos offered where they can't show: %+v", d)
	}
}

func TestThePassthroughNoteIsInTheMarksRow(t *testing.T) {
	ui.SetLogoNote("set -g allow-passthrough on in tmux shows each program's logo as its mark")
	t.Cleanup(func() { ui.SetLogoNote("") })
	s, h := themeState(t)
	s.HandleKey(h, press("j"))
	if d := s.settingRowDetail(); !strings.Contains(d.Explain, "set -g allow-passthrough on in tmux shows") {
		t.Errorf("%q", d.Explain)
	}
}
