package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// "Team file": on the Agents tab, on by default, saved the moment it
// changes, and an old settings file loads as on.
func TestTeamFileRow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowTeam
	if indexOfRow(tabSettingRows(TabAgents), r) < 0 {
		t.Fatalf("%s is not on the Agents tab", r.Title())
	}
	if r.label() != "Team file" || r.explanation() == "" || r.keysHint() == "" {
		t.Errorf("the row's words: %q %q %q", r.label(), r.explanation(), r.keysHint())
	}
	if s.SettingValue(r) != "on" || !s.Settings.TeamFile() {
		t.Errorf("default %q", s.SettingValue(r))
	}
	s.changeSetting(h, r, false)
	if s.Settings.TeamFile() || s.SettingValue(r) != "off" {
		t.Errorf("after a press: %q", s.SettingValue(r))
	}
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.TeamFile() {
		t.Errorf("file: %+v, %v", back, err)
	}
	s.changeSetting(h, r, false)
	if !s.Settings.TeamFile() {
		t.Error("a second press did not turn it back on")
	}
	if !keys.DefaultSettings().TeamFile() {
		t.Error("the default is off")
	}
}
