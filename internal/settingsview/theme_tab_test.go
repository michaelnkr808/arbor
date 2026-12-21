package settingsview

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/keys"
)

func themeState(t *testing.T) (*State, *fakeHost) {
	t.Helper()
	h := &fakeHost{ws: &fakeWS{}}
	s := newState(t, h, nil)
	for s.Tab() != TabTheme {
		s.HandleKey(h, press("]"))
	}
	s.HandleKey(h, press("j")) // on the Accent row
	if r, _ := s.page.row(); r != RowAccent {
		t.Fatalf("cursor is on %v, want Accent", r)
	}
	return s, h
}

// The Theme tab's Colours section holds the look rows, and no other tab has
// them.
func TestThemeTabHoldsColoursAndAccentOnly(t *testing.T) {
	s, _ := themeState(t)
	if got := tabSections(TabTheme)[0]; got.name != "Colours" || !slices.Equal(got.rows, []SettingRow{RowTheme, RowAccent, RowProgramMarks}) {
		t.Fatalf("Theme tab's first section = %v", got)
	}
	if RowTheme.label() != "Colours" || RowAccent.label() != "Accent" {
		t.Errorf("labels = %q, %q", RowTheme.label(), RowAccent.label())
	}
	for _, tab := range []Tab{TabAgents, TabAutopilot, TabAdvanced} {
		if slices.Contains(tabSettingRows(tab), RowTheme) || slices.Contains(tabSettingRows(tab), RowAccent) {
			t.Errorf("a look row is on %s", tabNames[tab])
		}
	}
	if s.RowCount() != len(tabSettingRows(TabTheme)) {
		t.Errorf("RowCount = %d", s.RowCount())
	}
}

func TestAccentRowCyclesPresetsAndSaves(t *testing.T) {
	s, h := themeState(t)
	if got := s.SettingValue(RowAccent); got != "theme" {
		t.Fatalf("default = %q, want theme", got)
	}
	for _, want := range keys.AccentPresetNames {
		s.cycleAccent(h)
		if got := s.SettingValue(RowAccent); got != want {
			t.Fatalf("cycle gave %q, want %q", got, want)
		}
		if s.Settings.AccentColour() != keys.AccentPresets[want] {
			t.Errorf("%s: colour = %q", want, s.Settings.AccentColour())
		}
	}
	saved, _ := keys.LoadSettings(s.SettingsPath)
	if saved.Accent != "teal" {
		t.Errorf("saved accent = %q, want teal", saved.Accent)
	}
	s.cycleAccent(h) // custom…: opens a box, saves nothing yet
	if !s.Editing() || s.Settings.Accent != "teal" {
		t.Fatalf("custom… did not open the box (editing %v, accent %q)", s.Editing(), s.Settings.Accent)
	}
	s.HandleKey(h, press("esc"))
	s.cycleAccent(h) // goes past the stop, back to theme
	if s.Editing() || s.Settings.Accent != "" || s.SettingValue(RowAccent) != "theme" {
		t.Errorf("after Esc the next press should give theme: editing %v, accent %q", s.Editing(), s.Settings.Accent)
	}
	saved, _ = keys.LoadSettings(s.SettingsPath)
	if saved.Accent != "" {
		t.Errorf("saved accent = %q, want none", saved.Accent)
	}
}

// A typed colour must be #rrggbb: anything else is refused with a plain
// message, the box stays open, and nothing is saved.
func TestAccentCustomHexIsValidated(t *testing.T) {
	for _, bad := range []string{"", "#", "blue", "4a8fe", "#4a8fe", "#4a8fe00", "#gggggg", "#4a 8fe0", "#4a8fe0;"} {
		s, h := themeState(t)
		for !s.Editing() {
			s.cycleAccent(h) // on to custom…
		}
		typeInBox(s, h, bad)
		if !s.Editing() || h.notice != BadAccentNotice || s.Settings.Accent != "teal" {
			t.Errorf("%q: editing %v, notice %q, accent %q; want refused", bad, s.Editing(), h.notice, s.Settings.Accent)
		}
	}
	s, h := themeState(t)
	s.Settings.Accent = "teal"
	s.cycleAccent(h) // custom…
	if !s.Editing() {
		t.Fatal("no box")
	}
	typeInBox(s, h, "#4A8FE0")
	if s.Editing() || s.Settings.Accent != "#4a8fe0" || s.SettingValue(RowAccent) != "custom #4a8fe0" {
		t.Errorf("editing %v, accent %q, value %q", s.Editing(), s.Settings.Accent, s.SettingValue(RowAccent))
	}
	saved, _ := keys.LoadSettings(s.SettingsPath)
	if saved.Accent != "#4a8fe0" || saved.AccentColour() != "#4a8fe0" {
		t.Errorf("saved = %q", saved.Accent)
	}
	// A saved colour that is not valid (hand-edited) means the palette's own.
	if (keys.Settings{Accent: "#12"}).AccentColour() != "" || (keys.Settings{Accent: "mauve"}).AccentColour() != "" {
		t.Error("an invalid saved accent should mean the palette's own")
	}
}

// Esc in the accent box must not make the Agent model row skip its "other…" stop.
func TestAccentEscDoesNotTouchAgentModelCycle(t *testing.T) {
	s, h := themeState(t)
	for !s.Editing() {
		s.cycleAccent(h)
	}
	s.HandleKey(h, press("esc"))
	if s.page.otherSkipped {
		t.Fatal("Esc in the accent box set the Agent model row's skip")
	}
	s.Settings.AgentModel = "default"
	s.page.tab, s.page.cursors[TabAgents] = TabAgents, slices.Index(tabSettingRows(TabAgents), RowAgentModel)
	s.cycleAgentModel(h) // next stop after default is other…: it must open the box
	if !s.Editing() {
		t.Error("the Agent model row skipped its other… stop after Esc on the accent box")
	}
}

// A colour too close to the background is refused with a plain note.
func TestAccentTooCloseToBackgroundIsRefused(t *testing.T) {
	s, h := themeState(t)
	for !s.Editing() {
		s.cycleAccent(h)
	}
	typeInBox(s, h, "#15161a") // nearly the dark background
	if !s.Editing() || h.notice != LowContrastNotice || s.Settings.Accent != "teal" {
		t.Errorf("editing %v, notice %q, accent %q; want refused", s.Editing(), h.notice, s.Settings.Accent)
	}
	typeInBox(s, h, "#4a8fe0")
	if s.Editing() || s.Settings.Accent != "#4a8fe0" {
		t.Errorf("a visible colour was refused: editing %v accent %q", s.Editing(), s.Settings.Accent)
	}
}

// A colour typed without the # is accepted (and saved with it).
func TestAccentHexWithoutHashIsAccepted(t *testing.T) {
	s, h := themeState(t)
	for !s.Editing() {
		s.cycleAccent(h)
	}
	typeInBox(s, h, "FF8800")
	if s.Editing() || s.Settings.Accent != "#ff8800" {
		t.Errorf("editing %v, accent %q; want #ff8800", s.Editing(), s.Settings.Accent)
	}
}
