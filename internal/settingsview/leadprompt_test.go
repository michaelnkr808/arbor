package settingsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// The "Lead prompt" row: on the Agents tab, named for what it is now (the
// file Arbor adds to each project lead's prompt), the default until changed,
// and a new file saved to settings.json and read back.
func TestLeadPromptRowRoundTrip(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	r := RowLeadPrompt
	if indexOfRow(tabSettingRows(TabAgents), r) < 0 {
		t.Fatalf("%s is not on the Agents tab", r.Title())
	}
	if r.Title() != "Lead prompt" || r.label() != "Lead prompt" {
		t.Errorf("names %q %q", r.Title(), r.label())
	}
	if why := r.explanation(); !strings.Contains(why, "lead") || !strings.Contains(why, "specialist never gets it") || !strings.Contains(why, "only reads") {
		t.Errorf("explanation %q", why)
	}
	if s.SettingValue(r) != keys.DefaultLeadPromptFile {
		t.Errorf("default %q", s.SettingValue(r))
	}
	file := filepath.Join(t.TempDir(), "lead.md")
	if err := os.WriteFile(file, []byte("Lead.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !s.saveLeadPrompt(h, file) || s.SettingValue(r) != file {
		t.Fatalf("saved %q, notice %q", s.SettingValue(r), h.notice)
	}
	back, err := keys.LoadSettings(s.SettingsPath)
	if err != nil || back.LeadPrompt() != file || back.LeadPromptFile != file {
		t.Errorf("file: %q, %v", back.LeadPromptFile, err)
	}
	if !s.saveLeadPrompt(h, "") {
		t.Fatal("empty refused")
	}
	if back, _ := keys.LoadSettings(s.SettingsPath); back.LeadPrompt() != keys.DefaultLeadPromptFile {
		t.Errorf("reset to %q", back.LeadPrompt())
	}
}
