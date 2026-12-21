package settingsview

import (
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// typeCommand opens the Checker command row's box, types line and presses
// enter. It reports whether the box closed (the line was saved).
func typeCommand(s *State, h *fakeHost, line string) bool {
	s.page.tab = TabAutopilot
	*s.page.cursor() = slices.Index(tabSettingRows(TabAutopilot), RowCheckerCommand)
	s.changeSetting(h, RowCheckerCommand, true)
	s.page.input.SetValue(line)
	s.handleSettingEdit(h, tea.KeyMsg{Type: tea.KeyEnter})
	return !s.page.editing
}

// The Autopilot tab has the Outside checker (Codex, custom command, off,
// saved the moment it changes) and the custom command row (typed as one
// line, kept as its words, read back the same from the file).
func TestCheckerRowsRoundTrip(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	rows := tabSettingRows(TabAutopilot)
	if !slices.Contains(rows, RowChecker) || !slices.Contains(rows, RowCheckerCommand) || slices.Contains(tabSettingRows(TabAdvanced), RowChecker) {
		t.Fatalf("the checker rows are not on the Autopilot tab: %v", rows)
	}
	for _, r := range []SettingRow{RowChecker, RowCheckerCommand} {
		if r.label() == "" || r.Title() == "" || r.explanation() == "" || r.keysHint() == "" {
			t.Errorf("the words of %v", r)
		}
	}
	if s.SettingValue(RowChecker) != "Codex" || s.SettingValue(RowCheckerCommand) != "(not set)" {
		t.Errorf("defaults %q %q", s.SettingValue(RowChecker), s.SettingValue(RowCheckerCommand))
	}
	var seen []string
	for range 3 {
		s.changeSetting(h, RowChecker, false)
		seen = append(seen, s.SettingValue(RowChecker))
		back, err := keys.LoadSettings(s.SettingsPath)
		if err != nil || back.Checker() != s.Settings.Checker() {
			t.Fatalf("file %q, live %q, %v", back.Checker(), s.Settings.Checker(), err)
		}
		if back.Checker() == keys.CheckerCustom && !strings.Contains(h.notice, "Command row") {
			t.Errorf("custom with no command says %q", h.notice)
		}
	}
	if want := []string{"custom command (not set)", "off", "Codex"}; !slices.Equal(seen, want) {
		t.Errorf("cycle %v, want %v", seen, want)
	}

	line := `gemini -p "review this; it's a diff" $(id)`
	if !typeCommand(s, h, line) {
		t.Fatalf("not saved: %q", h.notice)
	}
	want := []string{"gemini", "-p", "review this; it's a diff", "$(id)"}
	back, _ := keys.LoadSettings(s.SettingsPath)
	if !slices.Equal(back.OutsideCommand, want) || !slices.Equal(s.Settings.OutsideCommand, want) {
		t.Fatalf("saved %q", back.OutsideCommand)
	}
	// Shown as a line that reads back as the same words, and the box starts
	// from it.
	shown := s.SettingValue(RowCheckerCommand)
	if again, err := keys.SplitCommand(shown); err != nil || !slices.Equal(again, want) {
		t.Errorf("shown %q reads back as %q", shown, again)
	}
	s.changeSetting(h, RowCheckerCommand, true)
	if s.page.input.Value() != shown {
		t.Errorf("box starts at %q", s.page.input.Value())
	}
	s.handleSettingEdit(h, tea.KeyMsg{Type: tea.KeyEsc})

	// Refused lines keep the box open and the saved words.
	for _, bad := range []string{`gemini "open`, "./checker -x", "-p x"} {
		if typeCommand(s, h, bad) {
			t.Errorf("%q was saved", bad)
		}
		if !strings.HasPrefix(h.notice, "Not saved") {
			t.Errorf("%q says %q", bad, h.notice)
		}
		s.handleSettingEdit(h, tea.KeyMsg{Type: tea.KeyEsc})
	}
	back, _ = keys.LoadSettings(s.SettingsPath)
	if !slices.Equal(back.OutsideCommand, want) {
		t.Errorf("a refused line changed the file: %q", back.OutsideCommand)
	}
	s.changeSetting(h, RowChecker, false) // Codex -> custom
	if s.SettingValue(RowChecker) != "custom command" {
		t.Errorf("custom with a command is %q", s.SettingValue(RowChecker))
	}
	// Empty clears it.
	if !typeCommand(s, h, "") {
		t.Fatal("empty was refused")
	}
	if back, _ := keys.LoadSettings(s.SettingsPath); back.OutsideCommand != nil || back.Checker() != keys.CheckerCustom {
		t.Errorf("after clearing: %q %q", back.OutsideChecker, back.OutsideCommand)
	}
}

// "Checker may read" keeps the names typed, refuses a word that is not a
// variable name, and reads back from the file.
func TestCheckerEnvRowRoundTrip(t *testing.T) {
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	if !slices.Contains(tabSettingRows(TabAutopilot), RowCheckerEnv) || s.SettingValue(RowCheckerEnv) != "none" {
		t.Fatalf("row %v value %q", tabSettingRows(TabAutopilot), s.SettingValue(RowCheckerEnv))
	}
	open := func(line string) bool {
		s.page.tab = TabAutopilot
		*s.page.cursor() = slices.Index(tabSettingRows(TabAutopilot), RowCheckerEnv)
		s.changeSetting(h, RowCheckerEnv, true)
		s.page.input.SetValue(line)
		s.handleSettingEdit(h, tea.KeyMsg{Type: tea.KeyEnter})
		return !s.page.editing
	}
	if !open("GEMINI_API_KEY, GOOGLE_CLOUD_PROJECT") {
		t.Fatalf("refused: %q", h.notice)
	}
	back, _ := keys.LoadSettings(s.SettingsPath)
	if !slices.Equal(back.OutsideCheckerEnv, []string{"GEMINI_API_KEY", "GOOGLE_CLOUD_PROJECT"}) || s.SettingValue(RowCheckerEnv) != "GEMINI_API_KEY GOOGLE_CLOUD_PROJECT" {
		t.Errorf("saved %q", back.OutsideCheckerEnv)
	}
	if open("A=B") || !strings.HasPrefix(h.notice, "Not saved") {
		t.Errorf("A=B: %q", h.notice)
	}
	s.handleSettingEdit(h, tea.KeyMsg{Type: tea.KeyEsc})
	if !open("") {
		t.Fatal("empty refused")
	}
	if back, _ := keys.LoadSettings(s.SettingsPath); back.OutsideCheckerEnv != nil {
		t.Errorf("not cleared: %q", back.OutsideCheckerEnv)
	}
}
