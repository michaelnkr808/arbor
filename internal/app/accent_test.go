package app

import (
	"fmt"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// Choosing an accent on the Theme tab saves it and repaints at once, and the
// shown agent's tmux border label gets the new colour without a restart.
func TestAccentRowSavesAppliesAtOnceAndRepushesTheBorder(t *testing.T) {
	restoreTheme(t)
	t.Setenv(ui.KittyThemeEnv, filepath.Join(t.TempDir(), "gone.conf"))
	e := settingsEnv(t)
	s := &lookSidebar{}
	e.m.agents.UseLiveSidebar(s)
	onRow(e.m, settingsview.RowAccent)
	if ui.ThemeAccent != ui.ArborPalette.Accent {
		t.Fatalf("default accent = %s, want the palette's", ui.ThemeAccent)
	}
	press(e.m, "enter") // green
	want := keys.AccentPresets["green"]
	if string(ui.ThemeAccent) != want || ui.AccentStyle.GetForeground() != ui.ThemeAccent {
		t.Errorf("accent = %s (style %v), want %s at once", ui.ThemeAccent, ui.AccentStyle.GetForeground(), want)
	}
	if got := settingsOnDisk(t, e.settingsPath).Accent; got != "green" {
		t.Errorf("accent on disk = %q, want green", got)
	}
	press(e.m, "enter") // blue
	blue := lipgloss.Color(keys.AccentPresets["blue"])
	if e.m.theme.pushed.Accent != blue {
		t.Errorf("the Update after the key did not hand the border the new accent: pushed %v", e.m.theme.pushed.Accent)
	}
	e.m.theme.pushOK = false
	cmd := e.m.borderCmd()
	if cmd == nil {
		t.Fatal("no border command")
	}
	cmd()
	if n := len(s.looks); n == 0 || s.looks[n-1].Accent != ui.TmuxColour(blue) {
		t.Errorf("border looks %+v lack the blue accent", s.looks)
	}
}

// A saved accent is applied when Arbor starts, and wins over the accent of a
// kitty theme file as well as over Arbor's own.
func TestSavedAccentLoadsAtStartAndBeatsTheKittyPalette(t *testing.T) {
	restoreTheme(t)
	file := filepath.Join(t.TempDir(), "kitty.conf")
	themeFile(t, file, "#102030", 1) // its color3 (the accent) is #cc9900
	t.Setenv(ui.KittyThemeEnv, file)

	set := keys.DefaultSettings()
	set.Accent = "#4A8FE0"
	e := newHomeEnv(t, true, set)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40}) // the first Update is where the colours are set
	if string(ui.ThemeAccent) != "#4a8fe0" {
		t.Errorf("Arbor's own palette: accent = %s, want the saved #4a8fe0", ui.ThemeAccent)
	}

	set.Theme = keys.ThemeKitty
	e = newHomeEnv(t, true, set)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if ui.ThemeBG != "#102030" || !blueish(string(ui.ThemeAccent)) {
		t.Errorf("kitty palette: BG %s accent %s, want the kitty background and a blue (the saved #4a8fe0, lightened to read on that background)", ui.ThemeBG, ui.ThemeAccent)
	}
	// The kitty file changing keeps the accent.
	themeFile(t, file, "#405060", 2)
	e.m.Update(themeTickMsg{})
	if ui.ThemeBG != "#405060" || !blueish(string(ui.ThemeAccent)) {
		t.Errorf("after the file changed: BG %s accent %s", ui.ThemeBG, ui.ThemeAccent)
	}
	// Back to "theme": the palette's own accent returns.
	e.m.keys.Settings.Accent = ""
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if string(ui.ThemeAccent) == "#4a8fe0" {
		t.Error("clearing the accent left the old one")
	}
}

// blueish is true for a blue (the chosen #4a8fe0 or its readable version), and
// false for the kitty file's own yellow accent.
func blueish(hex string) bool {
	var r, g, b int
	if _, err := fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b); err != nil {
		return false
	}
	return b > r && b > g
}
