package settingsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestNewVersionsRow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowUpdates
	if indexOfRow(tabSettingRows(TabAdvanced), r) < 0 {
		t.Fatalf("%s is not on the Advanced tab", r.Title())
	}
	if r.label() != "New versions" || !strings.Contains(r.explanation(), "sends nothing about you") || r.keysHint() == "" {
		t.Errorf("the row's words: %q %q %q", r.label(), r.explanation(), r.keysHint())
	}
	if s.SettingValue(r) != "on" || !keys.DefaultSettings().UpdateLook() {
		t.Errorf("default %q", s.SettingValue(r))
	}
	s.changeSetting(h, r, false)
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.UpdateLook() || s.SettingValue(r) != "off" {
		t.Errorf("after a press: %q, file %+v, %v", s.SettingValue(r), back, err)
	}
	s.changeSetting(h, r, false)
	if !s.Settings.UpdateLook() {
		t.Error("a second press did not turn it back on")
	}
}

func TestNewVersionsHoldsForEveryOpenWindow(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	one := newState(t, h, nil)
	two := newState(t, h, nil)
	two.SettingsPath = one.SettingsPath
	saved := func() bool {
		t.Helper()
		s, err := keys.LoadSettings(one.SettingsPath)
		if err != nil {
			t.Fatal(err)
		}
		return s.UpdateLook()
	}
	one.changeSetting(h, RowUpdates, false)
	two.changeSetting(h, RowSweep, false)
	if saved() || two.Settings.UpdateLook() {
		t.Error("saving another setting in a second window turned it back on")
	}
	two.Settings.UpdateLookOff = false
	two.Ready = map[string]bool{two.otherProvider(): true}
	two.keepUpdateLook(&two.Settings)
	if two.Settings.UpdateLook() {
		t.Error("the switch of Arbor's own jobs would write the old value")
	}
	two.Settings.UpdateLookOff = false
	two.changeSetting(h, RowUpdates, false)
	if saved() || two.Settings.UpdateLook() {
		t.Error("turning it off where it still read on turned it on")
	}
	two.changeSetting(h, RowUpdates, false)
	one.changeSetting(h, RowSweep, false)
	if !saved() || !one.Settings.UpdateLook() {
		t.Error("the first window wrote its old off back")
	}
}
