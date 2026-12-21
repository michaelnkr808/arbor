package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestTheProgramMarksRowSwitchesSymbolsAndLettersAndSaves(t *testing.T) {
	s, h := themeState(t)
	s.HandleKey(h, press("j"))
	if r, _ := s.page.row(); r != RowProgramMarks {
		t.Fatalf("cursor is on %v, want Program marks", r)
	}
	if RowProgramMarks.label() != "Program marks" || s.SettingValue(RowProgramMarks) != keys.ProgramMarksSymbols {
		t.Fatalf("label %q value %q", RowProgramMarks.label(), s.SettingValue(RowProgramMarks))
	}
	s.HandleKey(h, press(" "))
	if s.SettingValue(RowProgramMarks) != keys.ProgramMarksLetters {
		t.Fatalf("after a press: %q", s.SettingValue(RowProgramMarks))
	}
	saved, _ := keys.LoadSettings(s.SettingsPath)
	if !saved.ProgramLetters() || saved.ProgramMarks != keys.ProgramMarksLetters {
		t.Errorf("saved %q", saved.ProgramMarks)
	}
	s.HandleKey(h, press("enter"))
	if s.SettingValue(RowProgramMarks) != keys.ProgramMarksSymbols {
		t.Fatalf("after a second press: %q", s.SettingValue(RowProgramMarks))
	}
	saved, _ = keys.LoadSettings(s.SettingsPath)
	if saved.ProgramLetters() {
		t.Errorf("saved %q", saved.ProgramMarks)
	}
	d := s.settingRowDetail()
	if !strings.Contains(d.Explain, "letters") || !strings.Contains(d.Keys, "symbols and letters") {
		t.Errorf("detail %+v", d)
	}
}
