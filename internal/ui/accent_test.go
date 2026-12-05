package ui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// The accent wins over the accent of whichever palette is in use, survives a
// change of palette, and going back to "" gives the palette's own again.
func TestAccentWinsOverEveryPalette(t *testing.T) {
	t.Cleanup(func() { SetAccent(""); ApplyTheme(ArborPalette) })
	other := ArborPalette
	other.Accent = "#112233"

	ApplyTheme(ArborPalette)
	SetAccent("#4a8fe0")
	if ThemeAccent != "#4a8fe0" || AccentStyle.GetForeground() != ThemeAccent {
		t.Fatalf("accent = %v, style %v; want #4a8fe0", ThemeAccent, AccentStyle.GetForeground())
	}
	ApplyTheme(other) // a kitty theme arriving later
	if ThemeAccent != "#4a8fe0" || CurrentPalette().Accent != "#4a8fe0" {
		t.Errorf("the palette's accent won over the chosen one: %v", ThemeAccent)
	}
	SetAccent("")
	if ThemeAccent != other.Accent {
		t.Errorf("back to theme: accent = %v, want the palette's %v", ThemeAccent, other.Accent)
	}
	ApplyTheme(ArborPalette)
	if ThemeAccent != ArborPalette.Accent {
		t.Errorf("accent = %v, want Arbor's own", ThemeAccent)
	}
}

// Every preset reads (3:1) on the dark palette and on light ones, on the
// background and on the selected row, and the red is apart from the killed red.
func TestPresetsReadOnLightAndDarkAndRedIsNotTheKilledRed(t *testing.T) {
	t.Cleanup(func() { SetAccent(""); ApplyTheme(ArborPalette) })
	light := ArborPalette
	light.BG, light.Text, light.Selected = "#fdf6e3", "#586e75", "#eee8d5"
	white := ArborPalette
	white.BG, white.Text, white.Selected = "#ffffff", "#222222", "#e8e8e8"
	for name, p := range map[string]Palette{"dark": ArborPalette, "solarized light": light, "white": white} {
		ApplyTheme(p)
		bg, _ := parseHex(string(p.BG))
		sel, _ := parseHex(string(p.Selected))
		for _, c := range []string{"#3fa564", "#4a8fe0", "#9a74d6", "#d6628f", "#cf3d66", "#2fa7a0"} {
			SetAccent(c)
			a, _ := parseHex(string(ThemeAccent))
			if contrast(a, bg) < 2.95 || contrast(a, sel) < 2.95 {
				t.Errorf("%s: %s drawn as %s is too faint (%.2f on bg, %.2f on selected)", name, c, ThemeAccent, contrast(a, bg), contrast(a, sel))
			}
		}
	}
	ApplyTheme(ArborPalette)
	SetAccent("#4a8fe0")
	if ThemeAccent != lipgloss.Color("#4a8fe0") {
		t.Errorf("a colour that already reads was changed: %s", ThemeAccent)
	}
	k, _ := parseHex(string(ArborPalette.Killed))
	r, _ := parseHex("#cf3d66")
	d := 0.0
	for i := range k {
		d += (k[i] - r[i]) * (k[i] - r[i])
	}
	if d < 45*45 {
		t.Errorf("the red preset is too near the killed red (distance squared %.0f)", d)
	}
}
