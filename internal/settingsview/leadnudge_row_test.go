package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// "Nudge a lead whose brief is stale after": on the Agents tab, 2 days by
// default, cycles through the day choices to off and back, saved the moment
// it changes, and an old settings file loads as 2 days.
func TestLeadNudgeRow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowLeadNudge
	if indexOfRow(tabSettingRows(TabAgents), r) < 0 {
		t.Fatalf("%s is not on the Agents tab", r.Title())
	}
	if r.Title() != "Nudge a lead whose brief is stale after" || r.label() == "" || r.explanation() == "" || r.keysHint() == "" {
		t.Errorf("the row's words: %q %q %q %q", r.Title(), r.label(), r.explanation(), r.keysHint())
	}
	if s.SettingValue(r) != "2 days" || keys.DefaultSettings().LeadBriefStaleAfter() != 2 {
		t.Errorf("default %q", s.SettingValue(r))
	}
	var seen []string
	for range 7 {
		s.changeSetting(h, r, false)
		seen = append(seen, s.SettingValue(r))
		back, err := keys.LoadSettings(s.SettingsPath)
		if err != nil || back.LeadBriefStaleAfter() != s.Settings.LeadBriefStaleAfter() {
			t.Fatalf("file: %+v, %v", back, err)
		}
	}
	want := []string{"3 days", "5 days", "7 days", "14 days", "off", "1 day", "2 days"}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("cycle %v, want %v", seen, want)
			break
		}
	}
	for range 5 {
		s.changeSetting(h, r, false)
	}
	back, _ := keys.LoadSettings(s.SettingsPath)
	if back.LeadBriefStaleAfter() != 0 || s.SettingValue(r) != "off" || back.LeadBriefStaleDays >= 0 {
		t.Errorf("off did not round trip: %+v %q", back.LeadBriefStaleDays, s.SettingValue(r))
	}
	// The retire row is its own setting.
	if back.RetireIdleAfter() != keys.DefaultRetireIdleDays {
		t.Errorf("the retire row changed: %d", back.RetireIdleAfter())
	}
}
