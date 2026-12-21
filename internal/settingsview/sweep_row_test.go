package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// "Tmux sweep": on the Advanced tab, on by default, saved the moment it
// changes, and an old settings file loads as on.
func TestSweepRow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowSweep
	if indexOfRow(tabSettingRows(TabAdvanced), r) < 0 {
		t.Fatalf("%s is not on the Advanced tab", r.Title())
	}
	if r.label() != "Tmux sweep" || r.explanation() == "" || r.keysHint() == "" {
		t.Errorf("the row's words: %q %q %q", r.label(), r.explanation(), r.keysHint())
	}
	if s.SettingValue(r) != "on" || !s.Settings.AutoSweep() {
		t.Errorf("default %q", s.SettingValue(r))
	}
	s.changeSetting(h, r, false)
	if s.Settings.AutoSweep() || s.SettingValue(r) != "off" {
		t.Errorf("after a press: %q", s.SettingValue(r))
	}
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.AutoSweep() {
		t.Errorf("file: %+v, %v", back, err)
	}
	s.changeSetting(h, r, false)
	if !s.Settings.AutoSweep() {
		t.Error("a second press did not turn it back on")
	}
	if !keys.DefaultSettings().AutoSweep() {
		t.Error("the default is off")
	}
}
