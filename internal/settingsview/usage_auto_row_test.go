package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestUsageAutoRow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowUsageAuto
	if indexOfRow(tabSettingRows(TabAutopilot), r) < 0 {
		t.Fatalf("%s is not on the Autopilot tab", r.Title())
	}
	if r.label() != "Refresh usage by itself" || r.explanation() == "" || r.keysHint() == "" {
		t.Errorf("the row's words: %q %q %q", r.label(), r.explanation(), r.keysHint())
	}
	if s.SettingValue(r) != "on" || !s.Settings.AutoUsage() {
		t.Errorf("default %q", s.SettingValue(r))
	}
	s.changeSetting(h, r, false)
	if s.Settings.AutoUsage() || s.SettingValue(r) != "off" {
		t.Errorf("after a press: %q", s.SettingValue(r))
	}
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.AutoUsage() {
		t.Errorf("file: %+v, %v", back, err)
	}
	s.changeSetting(h, r, false)
	if !s.Settings.AutoUsage() {
		t.Error("a second press did not turn it back on")
	}
	if !keys.DefaultSettings().AutoUsage() {
		t.Error("the default is off")
	}
}
