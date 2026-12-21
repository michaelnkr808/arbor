package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// The weekly hard stop row (the autopilot's usage stop): 90% by default,
// cycles 85, 90, 95, 100 and is saved the moment it changes.
func TestHardStopRowCyclesAndSaves(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if indexOfRow(tabSettingRows(TabAutopilot), RowHardStop) < 0 {
		t.Fatalf("%s is not on the Autopilot tab", RowHardStop.Title())
	}
	if RowHardStop.explanation() == "" || RowHardStop.label() == "" || RowHardStop.keysHint() == "" {
		t.Errorf("%s has no words", RowHardStop.Title())
	}
	if s.SettingValue(RowHardStop) != "90%" {
		t.Fatalf("default = %q", s.SettingValue(RowHardStop))
	}
	for _, want := range []string{"95%", "100%", "85%", "90%"} {
		s.changeSetting(h, RowHardStop, false)
		if got := s.SettingValue(RowHardStop); got != want {
			t.Fatalf("after a step = %q, want %q", got, want)
		}
	}
	s.changeSetting(h, RowHardStop, false)
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.HardStop() != 95 {
		t.Errorf("file: hard stop %d, %v", back.HardStop(), err)
	}
}

func indexOfRow(rows []SettingRow, r SettingRow) int {
	for i, x := range rows {
		if x == r {
			return i
		}
	}
	return -1
}
