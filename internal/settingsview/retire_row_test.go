package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// "Offer to retire idle specialists after": on the Agents tab, 3 days by
// default, cycles to off and back, saved the moment it changes, and an old
// settings file loads as 3 days.
func TestRetireRow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowRetire
	if indexOfRow(tabSettingRows(TabAgents), r) < 0 {
		t.Fatalf("%s is not on the Agents tab", r.Title())
	}
	if r.Title() != "Offer to retire idle specialists after" || r.label() == "" || r.explanation() == "" || r.keysHint() == "" {
		t.Errorf("the row's words: %q %q %q %q", r.Title(), r.label(), r.explanation(), r.keysHint())
	}
	if s.SettingValue(r) != "3 days" || keys.DefaultSettings().RetireIdleAfter() != 3 {
		t.Errorf("default %q", s.SettingValue(r))
	}
	var seen []string
	for range 7 {
		s.changeSetting(h, r, false)
		seen = append(seen, s.SettingValue(r))
		back, err := keys.LoadSettings(s.SettingsPath)
		if err != nil || back.RetireIdleAfter() != s.Settings.RetireIdleAfter() {
			t.Fatalf("file: %+v, %v", back, err)
		}
	}
	want := []string{"5 days", "7 days", "14 days", "off", "1 day", "2 days", "3 days"}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("cycle %v, want %v", seen, want)
			break
		}
	}
	s.changeSetting(h, r, false)
	s.changeSetting(h, r, false)
	s.changeSetting(h, r, false)
	s.changeSetting(h, r, false) // off
	back, _ := keys.LoadSettings(s.SettingsPath)
	if back.RetireIdleAfter() != 0 || s.SettingValue(r) != "off" {
		t.Errorf("off did not round trip: %+v %q", back.RetireIdleDays, s.SettingValue(r))
	}
}
