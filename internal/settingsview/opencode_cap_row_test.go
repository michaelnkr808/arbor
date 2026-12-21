package settingsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func TestOpenCodeCapRowCyclesAndSaves(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if indexOfRow(tabSettingRows(TabAutopilot), RowOpenCodeCap) < 0 {
		t.Fatalf("%s is not on the Autopilot tab", RowOpenCodeCap.Title())
	}
	if RowOpenCodeCap.explanation() == "" || RowOpenCodeCap.label() == "" || RowOpenCodeCap.keysHint() == "" {
		t.Errorf("%s has no words", RowOpenCodeCap.Title())
	}
	if s.SettingValue(RowOpenCodeCap) != "$2" {
		t.Fatalf("default = %q", s.SettingValue(RowOpenCodeCap))
	}
	for _, want := range []string{"$5", "$10", "$20", "$1", "$2"} {
		s.changeSetting(h, RowOpenCodeCap, false)
		if got := s.SettingValue(RowOpenCodeCap); got != want {
			t.Fatalf("after a step = %q, want %q", got, want)
		}
	}
	s.changeSetting(h, RowOpenCodeCap, false)
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.OpenCodeCap() != 5 {
		t.Errorf("file: cap %v, %v", back.OpenCodeCap(), err)
	}
}
