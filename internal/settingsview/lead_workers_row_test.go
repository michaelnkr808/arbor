package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestLeadsMayStartWorkersRow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowLeadWorkers
	if indexOfRow(tabSettingRows(TabAgents), r) < 0 {
		t.Fatalf("%s is not on the Agents tab", r.Title())
	}
	if r.Title() != "Leads may start workers without asking" || r.label() != "Workers without asking" || r.explanation() == "" || r.keysHint() != "␣ or ↵ turns it on or off" {
		t.Errorf("the row's words: %q %q %q %q", r.Title(), r.label(), r.explanation(), r.keysHint())
	}
	if s.SettingValue(r) != "off" || s.Settings.WorkersStartAlone() || keys.DefaultSettings().WorkersStartAlone() {
		t.Errorf("default %q", s.SettingValue(r))
	}
	s.changeSetting(h, r, false)
	if !s.Settings.WorkersStartAlone() || s.SettingValue(r) != "on" {
		t.Errorf("after a press: %q", s.SettingValue(r))
	}
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || !back.WorkersStartAlone() {
		t.Errorf("file: %+v, %v", back, err)
	}
	s.changeSetting(h, r, false)
	if s.Settings.WorkersStartAlone() {
		t.Error("a second press did not turn it back off")
	}
}
