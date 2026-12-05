package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The owner picks an accent on Settings, Theme tab: it is saved, the border
// label of the agent shown beside Arbor takes it at once, a typed #rrggbb is
// checked, and after quitting and reopening Arbor it is still the accent.
func TestAccentOnTheThemeTab(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	window := strings.TrimSpace(d.Tmux("display-message", "-p", "-t", pane, "#{window_id}"))
	accent := func() string {
		out, _ := d.TmuxErr("show-options", "-w", "-v", "-t", window, "@arbor-accent")
		return strings.TrimSpace(out)
	}
	saved := func() string {
		data, _ := os.ReadFile(filepath.Join(d.ArborHome, "settings.json"))
		return string(data)
	}
	onAccentRow := func(s string) bool { return strings.Contains(s, "Accent: ") && strings.Contains(s, "‹ Theme ›") }

	d.Keys(pane, ",")
	d.WaitScreen(pane, "Settings", func(s string) bool { return strings.Contains(s, "‹ General ›") })
	toThemeTab(d, pane)
	// The whole tab, not a read of a half-drawn one: Colours is drawn above
	// Accent.
	if s := d.WaitScreen(pane, "the Theme tab with Colours and Accent", func(s string) bool { return onAccentRow(s) && strings.Contains(s, "Colours: ") }); strings.Contains(s, "Theme: ") {
		t.Errorf("the Theme tab should list Colours and Accent:\n%s", s)
	}
	d.Keys(pane, "j", "Enter") // Accent: green
	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "the list", onList)
	// Settings is a page over the whole window, so the agent is shown after it.
	show(d, pane, name)
	d.Wait("the border label to take green", Timeout, func() bool { return accent() == "#3fa564" })
	d.Keys(pane, "Escape")
	d.Wait("the agent put back", Timeout, func() bool { _, _, ok := agentShownBeside(d, pane); return !ok })
	d.Keys(pane, ",")
	d.WaitScreen(pane, "Settings", func(s string) bool { return strings.Contains(s, "‹ General ›") })
	toThemeTab(d, pane)
	d.Keys(pane, "j")
	d.WaitScreen(pane, "the Accent row", func(s string) bool { return strings.Contains(s, "Accent: green") })
	if !strings.Contains(saved(), `"accent": "green"`) {
		t.Errorf("settings.json lacks the accent:\n%s", saved())
	}

	// On to custom…: a box opens; a bad colour is refused, a good one saved.
	for i := 0; i < 6; i++ {
		d.Keys(pane, "Enter")
	}
	d.WaitText(pane, "> #")
	d.Type(pane, "blue")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "six hex digits")
	if accent() != "#3fa564" && !strings.Contains(saved(), "teal") && !strings.Contains(saved(), "green") {
		t.Errorf("a refused colour changed the accent: %s", saved())
	}
	d.Keys(pane, "C-u")
	d.Type(pane, "#4A8FE0")
	d.Keys(pane, "Enter")
	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "the list", onList)
	show(d, pane, name)
	d.Wait("the border label to take the typed colour", Timeout, func() bool { return accent() == "#4a8fe0" })
	if !strings.Contains(saved(), `"accent": "#4a8fe0"`) {
		t.Errorf("settings.json lacks the typed accent:\n%s", saved())
	}

	// Quit and reopen: still saved, and the row says so.
	d.Keys(pane, "Escape") // puts the agent back
	d.Wait("the agent put back", Timeout, func() bool { _, _, ok := agentShownBeside(d, pane); return !ok })
	d.Keys(pane, "q")
	d.Wait("Arbor to quit", Timeout, func() bool { return !d.HasSession("main") })
	pane = d.StartArbor("main")
	toList(d, pane)
	d.Keys(pane, ",")
	d.WaitScreen(pane, "Settings", func(s string) bool { return strings.Contains(s, "‹ General ›") })
	toThemeTab(d, pane)
	d.WaitScreen(pane, "the Theme tab", onAccentRow)
	d.Keys(pane, "j")
	d.WaitText(pane, "custom #4a8fe0")
}

// toThemeTab presses ] one tab at a time, waiting for each tab to be selected
// before the next press: keys that arrive together are refused as a burst.
func toThemeTab(d *Desk, pane string) {
	d.T.Helper()
	for _, tab := range []string{"Backends", "Notifications", "Theme"} {
		d.Keys(pane, "]")
		d.WaitScreen(pane, "the "+tab+" tab", func(s string) bool { return strings.Contains(s, "‹ "+tab+" ›") })
	}
}
