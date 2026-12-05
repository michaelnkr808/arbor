package ui

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Reading the user's kitty theme. The idea in plain words:
// kitty keeps the colours of the current theme in one small text file; Arbor
// reads the few that matter and fits them to its ten slots.

// KittyThemeEnv names the environment variable that points at another theme
// file (the tests use it; the user's real file is never touched).
const KittyThemeEnv = "ARBOR_KITTY_THEME"

// KittyThemePath is the theme file to read: $ARBOR_KITTY_THEME, else
// ~/.config/kitty/current-theme.conf.
func KittyThemePath() string {
	if p := os.Getenv(KittyThemeEnv); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "kitty", "current-theme.conf")
}

// ParseKitty reads the lines of a kitty config ("key value", "#" comments)
// into a map. A repeated key keeps its last value.
func ParseKitty(text string) map[string]string {
	conf := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.IndexAny(line, " \t")
		if i < 0 {
			continue
		}
		conf[line[:i]] = strings.TrimSpace(line[i+1:])
	}
	return conf
}

// rgb is a colour as three 0..255 numbers.
type rgb [3]float64

// parseHex reads "#rrggbb" or "#rgb" (kitty allows both).
func parseHex(s string) (rgb, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return rgb{}, false
	}
	var r, g, b int
	if n, err := fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b); err != nil || n != 3 {
		return rgb{}, false
	}
	return rgb{float64(r), float64(g), float64(b)}, true
}

func (c rgb) color() lipgloss.Color {
	return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", int(math.Round(c[0])), int(math.Round(c[1])), int(math.Round(c[2]))))
}

// blend is a*(1-t) + b*t, so t=0 gives a and t=1 gives b.
func blend(a, b rgb, t float64) rgb {
	return rgb{a[0]*(1-t) + b[0]*t, a[1]*(1-t) + b[1]*t, a[2]*(1-t) + b[2]*t}
}

// luminance is the WCAG relative luminance.
func (c rgb) luminance() float64 {
	lin := func(v float64) float64 {
		v /= 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c[0]) + 0.7152*lin(c[1]) + 0.0722*lin(c[2])
}

// contrast is the WCAG contrast ratio of two colours, 1 to 21.
func contrast(a, b rgb) float64 {
	la, lb := a.luminance(), b.luminance()
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// minDimContrast is how far color8 must stand out from the background to be
// used as the dim colour.
const minDimContrast = 3.0

// KittyPalette fits a parsed kitty theme to Arbor's slots. A key that is
// missing or is not a colour leaves the Arbor value in that slot.
//
//	BG = background, Text = foreground
//	Selected = the foreground blended 26% over the background (a quiet row
//	      tint; kitty's own selection colours are an inverse highlight, a
//	      bar of the text colour, so they are not used as a row background)
//	Accent = color3, Working = color4, Done = color2, Killed = color1
//	Needs = half way between color1 and color3
//	Dim = color8 when it has 3:1 contrast against the background, else the
//	      foreground blended 55% toward the background
//	Border = the foreground blended 18% (more if too faint) over the background
//
// Every text colour is then checked against both the background and the
// selected row: below 4.5:1 (Text) or 3:1 (the rest) it is pushed toward the
// foreground, or away from the background when that is not enough, keeping
// its hue as long as it can.
func KittyPalette(conf map[string]string) Palette {
	p := ArborPalette
	get := func(key string) (rgb, bool) {
		v, ok := conf[key]
		if !ok {
			return rgb{}, false
		}
		return parseHex(v)
	}
	set := func(dst *lipgloss.Color, key string) {
		if c, ok := get(key); ok {
			*dst = c.color()
		}
	}
	set(&p.BG, "background")
	set(&p.Text, "foreground")
	set(&p.Accent, "color3")
	set(&p.Working, "color4")
	set(&p.Done, "color2")
	set(&p.Killed, "color1")
	if c1, ok := get("color1"); ok {
		if c3, ok := get("color3"); ok {
			p.Needs = blend(c1, c3, 0.5).color()
		}
	}
	// Dim and Border are worked out from the background and text now in p, so
	// they suit whichever of the two the theme gave.
	bg, _ := parseHex(string(p.BG))
	fg, _ := parseHex(string(p.Text))
	_, hasFG := get("foreground")
	if c8, ok := get("color8"); ok && contrast(c8, bg) >= minDimContrast {
		p.Dim = c8.color()
	} else if hasFG {
		p.Dim = blend(fg, bg, 0.55).color()
	}
	if hasFG {
		// 18% of the way, more when that is too faint to see (a light theme
		// whose text is itself soft), but never past 40%.
		mix := 0.18
		for mix < 0.4 && contrast(blend(bg, fg, mix), bg) < minBorderContrast {
			mix += 0.02
		}
		p.Border = blend(bg, fg, mix).color()
		p.Selected = blend(bg, fg, selectedMix).color()
	}
	// Readability: every text colour against the background and the row.
	sel, _ := parseHex(string(p.Selected))
	fit := func(dst *lipgloss.Color, floor float64, keepHue bool) {
		c, ok := parseHex(string(*dst))
		if ok {
			*dst = readable(c, fg, bg, sel, floor, keepHue).color()
		}
	}
	fit(&p.Text, minTextContrast, false)
	fit(&p.Dim, minDimContrast, false)
	// The coloured ones darken (light theme) or lighten (dark theme) first, so
	// they keep their hue; only if that cannot pass do they go toward the text.
	for _, dst := range []*lipgloss.Color{&p.Accent, &p.Needs, &p.Working, &p.Done, &p.Killed} {
		fit(dst, minDimContrast, true)
	}
	return p
}

// minBorderContrast is how much the border must stand out from the background
// to be seen at all.
const minBorderContrast = 1.3

// selectedMix is how much of the foreground the selected row's tint holds.
const selectedMix = 0.26

// minTextContrast is the floor for the main text colour.
const minTextContrast = 4.5

// readable returns c, or the nearest colour that has at least floor contrast
// with both bg and sel. By default it moves toward fg, and when even fg is not
// enough on toward black (light background) or white (dark background). With
// keepHue it goes to black or white first (which keeps the hue) and only then
// toward fg.
func readable(c, fg, bg, sel rgb, floor float64, keepHue bool) rgb {
	ok := func(x rgb) bool {
		x, _ = parseHex(string(x.color())) // as it will be drawn: rounded to whole numbers
		return contrast(x, bg) >= floor && contrast(x, sel) >= floor
	}
	if ok(c) {
		return c
	}
	extreme := rgb{255, 255, 255}
	if bg.luminance() > 0.5 {
		extreme = rgb{0, 0, 0}
	}
	targets := []rgb{fg, extreme}
	if keepHue {
		targets = []rgb{extreme, fg} // darken or lighten first: the hue stays
	}
	for _, target := range targets {
		for t := 0.05; t <= 1.0001; t += 0.05 {
			if x := blend(c, target, t); ok(x) {
				return x
			}
		}
		c = blend(c, target, 1)
	}
	return c
}

// kittyColourKeys are the keys KittyPalette reads.
var kittyColourKeys = []string{"background", "foreground", "selection_background", "color1", "color2", "color3", "color4", "color8"}

// KittySetsColours reports whether the theme sets any colour Arbor uses.
func KittySetsColours(conf map[string]string) bool {
	for _, k := range kittyColourKeys {
		if _, ok := parseHex(conf[k]); ok {
			return true
		}
	}
	return false
}

// LoadKitty reads the theme file at path and fits it to a Palette. sets is
// false when the file is readable but gives none of the colours Arbor uses.
func LoadKitty(path string) (p Palette, sets bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ArborPalette, false, err
	}
	conf := ParseKitty(string(data))
	return KittyPalette(conf), KittySetsColours(conf), nil
}
