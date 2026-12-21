package scenario

import (
	"strings"
	"testing"
)

// The owner presses / on Settings, types a few letters of a setting without
// knowing its tab, and Enter takes them to it. Esc leaves the page as it was.
func TestSettingsSearchFindsASettingOnAnotherTab(t *testing.T) {
	d, pane := open(t)
	d.Keys(pane, ",")
	d.WaitScreen(pane, "Settings", func(s string) bool { return strings.Contains(s, "‹ Agents ›") })

	d.Keys(pane, "/")
	d.WaitScreen(pane, "the search box", func(s string) bool {
		return strings.Contains(s, "/ █") && strings.Contains(s, "Theme › Colours › Accent")
	})
	d.Type(pane, "accent")
	// The whole frame, not a read of a half-drawn one: no row of another tab is left.
	d.WaitScreen(pane, "only the accent row", func(s string) bool {
		return strings.Contains(s, "/ accent█") && strings.Contains(s, "Theme › Colours › Accent: ") && !strings.Contains(s, "Agents › ") && !strings.Contains(s, "Advanced › ")
	})
	d.Type(pane, "zzz")
	d.WaitText(pane, "No setting matches \"accentzzz\"")
	d.Keys(pane, "BSpace", "BSpace", "BSpace")
	d.WaitText(pane, "Theme › Colours › Accent: ")

	// Esc closes the box and leaves the page on Agents, not on Home.
	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "Agents again", func(s string) bool { return strings.Contains(s, "‹ Agents ›") && strings.Contains(s, "↵ edit") })

	// Enter lands on the row, on its own tab.
	d.Keys(pane, "/")
	d.Type(pane, "accent")
	d.WaitText(pane, "/ accent█")
	d.Keys(pane, "Enter")
	// The right pane names the row the cursor landed on (Colours is the other Theme row).
	d.WaitScreen(pane, "the Theme tab on Accent", func(s string) bool {
		return strings.Contains(s, "‹ Theme ›") && strings.Contains(s, "▎  Accent: ") && strings.Contains(s, "Accent colour")
	})
}
