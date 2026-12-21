package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// "After an answer, go to the next agent that needs you": on the Theme tab,
// off by default, and saved the moment it changes.
func TestNextAfterAnswerRow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowNextAfterAnswer
	if indexOfRow(tabSettingRows(TabTheme), r) < 0 {
		t.Fatalf("%s is not on the Theme tab", r.Title())
	}
	if r.Title() != "After an answer, go to the next agent that needs you" || r.explanation() == "" || r.label() == "" {
		t.Errorf("the row's words: %q %q %q", r.Title(), r.label(), r.explanation())
	}
	if s.SettingValue(r) != "off" || s.Settings.NextAfterAnswer {
		t.Errorf("default %q", s.SettingValue(r))
	}
	s.changeSetting(h, r, false)
	if !s.Settings.NextAfterAnswer || s.SettingValue(r) != "on" {
		t.Errorf("after a press: %q", s.SettingValue(r))
	}
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || !back.NextAfterAnswer {
		t.Errorf("file: %+v, %v", back, err)
	}
	s.changeSetting(h, r, false)
	if s.Settings.NextAfterAnswer {
		t.Error("a second press did not turn it off")
	}
}
