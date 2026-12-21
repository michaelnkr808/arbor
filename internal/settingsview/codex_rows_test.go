package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// The three Codex rows on the Autopilot tab: checks per day (6 by default,
// cycles to off and back), auto review and decisions-log read (on by default,
// on/off), each saved the moment it changes and read back from the file.
func TestCodexRowsRoundTrip(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	for _, r := range []SettingRow{RowCodexChecks, RowCodexAuto, RowCodexRead} {
		if indexOfRow(tabSettingRows(TabAutopilot), r) < 0 {
			t.Fatalf("%s is not on the Autopilot tab", r.Title())
		}
		if r.label() == "" || r.explanation() == "" || r.keysHint() == "" {
			t.Errorf("the words of %v", r)
		}
	}
	if RowCodexChecks.Title() != "Outside checks per day" || RowCodexAuto.Title() != "Review autopilot pull requests" || RowCodexRead.Title() != "Read the leads' decisions logs" {
		t.Error("the row titles")
	}
	if s.SettingValue(RowCodexChecks) != "6" || s.SettingValue(RowCodexAuto) != "off" || s.SettingValue(RowCodexRead) != "on" {
		t.Errorf("defaults %q %q %q", s.SettingValue(RowCodexChecks), s.SettingValue(RowCodexAuto), s.SettingValue(RowCodexRead))
	}
	var seen []string
	for range 6 {
		s.changeSetting(h, RowCodexChecks, false)
		seen = append(seen, s.SettingValue(RowCodexChecks))
		back, err := keys.LoadSettings(s.SettingsPath)
		if err != nil || back.CodexChecksPerDay() != s.Settings.CodexChecksPerDay() {
			t.Fatalf("file: %+v, %v", back, err)
		}
	}
	want := []string{"10", "20", "off", "2", "4", "6"}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("cycle %v, want %v", seen, want)
		}
	}
	for range 3 {
		s.changeSetting(h, RowCodexChecks, false)
	}
	back, _ := keys.LoadSettings(s.SettingsPath)
	if back.CodexChecksPerDay() != 0 || s.SettingValue(RowCodexChecks) != "off" {
		t.Errorf("off did not round trip: %d", back.CodexChecksPerDay())
	}
	s.changeSetting(h, RowCodexAuto, false)
	s.changeSetting(h, RowCodexAuto, false)
	s.changeSetting(h, RowCodexRead, false)
	back, _ = keys.LoadSettings(s.SettingsPath)
	if back.CodexAutoReview() || back.CodexRead() || s.SettingValue(RowCodexAuto) != "off" || s.SettingValue(RowCodexRead) != "off" {
		t.Errorf("the switches did not turn off: %+v", back)
	}
	s.changeSetting(h, RowCodexAuto, false)
	back, _ = keys.LoadSettings(s.SettingsPath)
	if !back.CodexAutoReview() || back.CodexRead() {
		t.Errorf("one switch changed the other: %+v", back)
	}
	// An old settings file, with none of the rows, loads as the defaults.
	if d := keys.DefaultSettings(); d.CodexChecksPerDay() != 6 || d.CodexAutoReview() || !d.CodexRead() {
		t.Errorf("defaults %+v", d)
	}
}
