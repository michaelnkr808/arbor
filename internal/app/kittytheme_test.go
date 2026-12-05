package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/settingsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// themeFile writes a kitty theme with the given background to a temp file,
// points ARBOR_KITTY_THEME at it, and gives it a distinct modification time.
func themeFile(t *testing.T, path, bg string, secs int) {
	t.Helper()
	text := "foreground #eeeeee\nbackground " + bg + "\ncolor3 #cc9900\ncolor8 #888888\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Unix(1_700_000_000+int64(secs), 0)
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func restoreTheme(t *testing.T) {
	t.Helper()
	saved := ui.CurrentPalette()
	said, asked := ui.TerminalColours()
	t.Cleanup(func() {
		ui.SetAccent("")
		ui.ApplyTheme(saved)
		ui.SetThemeNote("")
		if asked {
			ui.SetTerminalColours(said)
		} else {
			ui.ForgetTerminalColours()
		}
	})
}

func TestThemeRowSavesAndSwitchesBothWays(t *testing.T) {
	restoreTheme(t)
	file := filepath.Join(t.TempDir(), "kitty.conf")
	themeFile(t, file, "#102030", 1)
	t.Setenv(ui.KittyThemeEnv, file)

	e := settingsEnv(t)
	onRow(e.m, settingsview.RowTheme)
	if got := e.m.keys.SettingValue(settingsview.RowTheme); got != "Arbor" {
		t.Fatalf("default value = %q, want Arbor", got)
	}
	press(e.m, "enter")
	if got := settingsOnDisk(t, e.settingsPath).Theme; got != "kitty" {
		t.Fatalf("theme on disk = %q, want kitty (the saved word stays)", got)
	}
	if got := e.m.keys.SettingValue(settingsview.RowTheme); got != "terminal" {
		t.Errorf("the row shows %q, want terminal", got)
	}
	if ui.ThemeBG != "#102030" {
		t.Errorf("after switching to kitty the background is %s, want #102030", ui.ThemeBG)
	}
	press(e.m, "enter")
	if got := settingsOnDisk(t, e.settingsPath).Theme; got != "Arbor" {
		t.Errorf("theme on disk = %q, want Arbor", got)
	}
	if ui.CurrentPalette() != ui.ArborPalette {
		t.Errorf("switching back did not restore Arbor's palette: %+v", ui.CurrentPalette())
	}
}

func TestThemeWatcherPicksUpARewrittenFile(t *testing.T) {
	restoreTheme(t)
	file := filepath.Join(t.TempDir(), "kitty.conf")
	themeFile(t, file, "#102030", 1)
	t.Setenv(ui.KittyThemeEnv, file)

	e := settingsEnv(t)
	onRow(e.m, settingsview.RowTheme)
	press(e.m, "enter")
	if ui.ThemeBG != "#102030" {
		t.Fatalf("BG = %s", ui.ThemeBG)
	}
	// An unchanged file changes nothing and keeps the check going.
	if _, cmd := e.m.Update(themeTickMsg{}); cmd == nil {
		t.Error("the check should ask for the next one while the theme is kitty")
	}
	themeFile(t, file, "#405060", 2)
	e.m.Update(themeTickMsg{})
	if ui.ThemeBG != "#405060" {
		t.Errorf("after the file was rewritten BG = %s, want #405060", ui.ThemeBG)
	}
}

func TestThemeMissingFileFallsBackWithANote(t *testing.T) {
	restoreTheme(t)
	ui.SetTerminalColours(ui.TermColours{}) // the terminal said nothing
	dir := t.TempDir()
	file := filepath.Join(dir, "gone.conf")
	t.Setenv(ui.KittyThemeEnv, file)

	e := settingsEnv(t)
	onRow(e.m, settingsview.RowTheme)
	press(e.m, "enter") // must not crash
	if ui.CurrentPalette() != ui.NoBackgroundPalette {
		t.Errorf("a missing file with no answer from the terminal should paint no background, got %+v", ui.CurrentPalette())
	}
	if !strings.Contains(ui.ThemeNote(), "did not say its colours") || strings.Contains(ui.ThemeNote(), "kitty") {
		t.Errorf("note = %q", ui.ThemeNote())
	}
	send(e.m, nil)
	if !strings.Contains(ansi.Strip(e.m.View()), "Arbor draws on its own background") {
		t.Errorf("the Theme row's detail does not say what Arbor is doing:\n%s", ansi.Strip(e.m.View()))
	}
	// The file appears: the next check picks it up and clears the note.
	themeFile(t, file, "#334455", 3)
	e.m.Update(themeTickMsg{})
	if ui.ThemeBG != "#334455" || ui.ThemeNote() != "" {
		t.Errorf("BG = %s, note = %q", ui.ThemeBG, ui.ThemeNote())
	}
}

// With no theme file, the terminal's own colours (asked at startup) make the
// palette: the list's background is the terminal's background.
func TestThemeMissingFileUsesTheTerminalsColours(t *testing.T) {
	restoreTheme(t)
	said := ui.TermColours{FG: "#ddccbb", BG: "#201c18"}
	ui.SetTerminalColours(said)
	t.Setenv(ui.KittyThemeEnv, filepath.Join(t.TempDir(), "gone.conf"))

	e := settingsEnv(t)
	onRow(e.m, settingsview.RowTheme)
	press(e.m, "enter")
	if ui.ThemeBG != "#201c18" || ui.ThemeText != "#ddccbb" {
		t.Errorf("BG %s Text %s, want the terminal's", ui.ThemeBG, ui.ThemeText)
	}
	if ui.CurrentPalette() != ui.TerminalPalette(said) {
		t.Errorf("palette = %+v", ui.CurrentPalette())
	}
	if ui.ThemeNote() != "Arbor is using your terminal's colours." {
		t.Errorf("note = %q", ui.ThemeNote())
	}
}

// lookSidebar is a stand-in live view that records the border looks it gets.
type lookSidebar struct {
	stubSidebar
	looks []tmuxdesk.BorderLook
}

func (s *lookSidebar) SetBorderLook(_ context.Context, l tmuxdesk.BorderLook) error {
	s.looks = append(s.looks, l)
	return nil
}

// The tmux border colours follow the palette in use, also the one learned
// from the terminal and the one with no background (written as tmux colours).
func TestBorderLookFollowsTheTerminalPalette(t *testing.T) {
	restoreTheme(t)
	t.Setenv(ui.KittyThemeEnv, filepath.Join(t.TempDir(), "gone.conf"))
	for _, tc := range []struct {
		said         ui.TermColours
		line, accent string
	}{
		{ui.TermColours{}, "colour8", "colour3"},
		{ui.TermColours{FG: "#ddccbb", BG: "#201c18"}, string(ui.TerminalPalette(ui.TermColours{FG: "#ddccbb", BG: "#201c18"}).Border), string(ui.TerminalPalette(ui.TermColours{FG: "#ddccbb", BG: "#201c18"}).Accent)},
	} {
		ui.SetTerminalColours(tc.said)
		e := settingsEnv(t)
		s := &lookSidebar{}
		e.m.agents.UseLiveSidebar(s)
		onRow(e.m, settingsview.RowTheme)
		press(e.m, "enter")
		e.m.theme.pushOK = false
		cmd := e.m.borderCmd()
		if cmd == nil {
			t.Fatal("no border command")
		}
		cmd()
		if n := len(s.looks); n == 0 || s.looks[n-1] != (tmuxdesk.BorderLook{Line: tc.line, Accent: tc.accent}) {
			t.Errorf("terminal said %+v: border looks %+v, want %s / %s", tc.said, s.looks, tc.line, tc.accent)
		}
		ui.ApplyTheme(ui.ArborPalette)
	}
}

func TestThemeTickStopsWhenSettingIsArbor(t *testing.T) {
	restoreTheme(t)
	e := settingsEnv(t)
	if _, cmd := e.m.Update(themeTickMsg{}); cmd != nil {
		t.Error("no check should be scheduled while the theme is Arbor")
	}
}

func TestThemeFileWithNoColoursSaysSoAndClearsWhenItGainsSome(t *testing.T) {
	restoreTheme(t)
	file := filepath.Join(t.TempDir(), "kitty.conf")
	if err := os.WriteFile(file, []byte("# foreground #dddddd\n# background #030017\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(ui.KittyThemeEnv, file)
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowTheme)
	press(e.m, "enter")
	if ui.CurrentPalette() != ui.ArborPalette {
		t.Error("a file with no colours should leave Arbor's palette")
	}
	if !strings.Contains(ui.ThemeNote(), "sets no colours") {
		t.Errorf("note = %q", ui.ThemeNote())
	}
	if v := e.m.View(); !strings.Contains(v, "sets no") || !strings.Contains(v, "so Arbor is using its own.") {
		t.Errorf("detail lacks the note:\n%s", ansi.Strip(e.m.View()))
	}
	themeFile(t, file, "#334455", 5)
	e.m.Update(themeTickMsg{})
	if ui.ThemeBG != "#334455" || ui.ThemeNote() != "" {
		t.Errorf("BG = %s, note = %q", ui.ThemeBG, ui.ThemeNote())
	}
}

// A settings file that says "terminal" (not the saved word) still takes the
// terminal's colours, and the row shows "terminal".
func TestThemeFileSayingTerminalIsTheSameChoice(t *testing.T) {
	restoreTheme(t)
	said := ui.TermColours{FG: "#ddccbb", BG: "#201c18"}
	ui.SetTerminalColours(said)
	t.Setenv(ui.KittyThemeEnv, filepath.Join(t.TempDir(), "gone.conf"))
	s := keys.DefaultSettings()
	s.Theme = keys.ThemeTerminal
	e := newHomeEnv(t, true, s)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if ui.CurrentPalette() != ui.TerminalPalette(said) {
		t.Errorf("palette = %+v, want the terminal's", ui.CurrentPalette())
	}
	if got := e.m.keys.SettingValue(settingsview.RowTheme); got != "terminal" {
		t.Errorf("the row shows %q", got)
	}
}

// Switched to the terminal choice in a run that did not ask the terminal (it
// is asked only when the answer will be used): no background, and the note
// says the colours come at the next start.
func TestThemeTerminalChosenInARunThatDidNotAsk(t *testing.T) {
	restoreTheme(t)
	ui.ForgetTerminalColours()
	t.Setenv(ui.KittyThemeEnv, filepath.Join(t.TempDir(), "gone.conf"))
	e := settingsEnv(t)
	onRow(e.m, settingsview.RowTheme)
	press(e.m, "enter")
	if ui.CurrentPalette() != ui.NoBackgroundPalette {
		t.Errorf("palette = %+v", ui.CurrentPalette())
	}
	if !strings.Contains(ui.ThemeNote(), "next time it starts") {
		t.Errorf("note = %q", ui.ThemeNote())
	}
}

// The terminal is asked at startup only when its answer will be used: the
// terminal choice saved and no readable theme file.
func TestWantsTerminalColoursOnlyWhenTheAnswerIsUsed(t *testing.T) {
	present := filepath.Join(t.TempDir(), "kitty.conf")
	themeFile(t, present, "#102030", 1)
	missing := filepath.Join(t.TempDir(), "gone.conf")
	for _, tc := range []struct {
		theme, file string
		want        bool
	}{
		{"", missing, false},
		{keys.ThemeArbor, missing, false},
		{keys.ThemeKitty, present, false}, // the Mac: the file decides
		{keys.ThemeKitty, missing, true},
		{keys.ThemeTerminal, missing, true},
		{keys.ThemeTerminal, present, false},
	} {
		t.Setenv(ui.KittyThemeEnv, tc.file)
		s := keys.DefaultSettings()
		s.Theme = tc.theme
		e := newHomeEnv(t, true, s)
		if got := e.m.WantsTerminalColours(); got != tc.want {
			t.Errorf("theme %q, file %s: asks = %v, want %v", tc.theme, filepath.Base(tc.file), got, tc.want)
		}
	}
}
