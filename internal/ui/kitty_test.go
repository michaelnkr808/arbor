package ui

import (
	"math"
	"os"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestParseKittyReadsKeysAndSkipsComments(t *testing.T) {
	conf := ParseKitty("# comment\n\nforeground   #aabbcc\nbackground\t#001122\n# color1 #ffffff\ncolor1 #101010\ncolor1 #202020\nlonely\n")
	if conf["foreground"] != "#aabbcc" || conf["background"] != "#001122" {
		t.Errorf("conf = %v", conf)
	}
	if conf["color1"] != "#202020" {
		t.Errorf("a repeated key keeps its last value, got %q", conf["color1"])
	}
	if _, ok := conf["lonely"]; ok {
		t.Error("a line with no value is not a setting")
	}
}

// A current-theme.conf with every colour line commented out, so it gives nothing and every slot
// falls back to Arbor's value.
func TestKittyCommentedOutFileFallsBackToArbor(t *testing.T) {
	data, err := os.ReadFile("testdata/kitty-current-theme.conf")
	if err != nil {
		t.Fatal(err)
	}
	if got := KittyPalette(ParseKitty(string(data))); got != ArborPalette {
		t.Errorf("palette = %+v, want Arbor's", got)
	}
}

func TestKittyPaletteMapping(t *testing.T) {
	p, err := LoadKittyPalette("testdata/kitty-ayu.conf")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]lipgloss.Color{
		"BG":      {p.BG, "#0e1419"},
		"Text":    {p.Text, "#e5e1cf"},
		"Accent":  {p.Accent, "#e6c446"},
		"Working": {p.Working, "#36a3d9"},
		"Done":    {p.Done, "#b8cc52"},
	}
	for name, v := range want {
		if v[0] != v[1] {
			t.Errorf("%s = %s, want %s", name, v[0], v[1])
		}
	}
}

func TestKittyDimFallsBackWhenColor8IsInvisible(t *testing.T) {
	// color8 #323232 on #0e1419 is far below 3:1, so Dim is the foreground
	// 55% of the way to the background.
	p, _ := LoadKittyPalette("testdata/kitty-ayu.conf")
	if p.Dim == "#323232" {
		t.Fatal("the invisible color8 was used as Dim")
	}
	bg, _ := parseHex(string(p.BG))
	if c := contrast(mustHex(t, string(p.Dim)), bg); c < 2 {
		t.Errorf("fallback dim has contrast %.2f, still hard to read", c)
	}
	if c := contrast(mustHex(t, string(p.Dim)), bg); c < minDimContrast {
		t.Errorf("dim contrast %.2f is below the floor", c)
	}
	// A readable color8 is used as it is.
	p = KittyPalette(map[string]string{"foreground": "#ffffff", "background": "#000000", "color8": "#808080"})
	if p.Dim != "#808080" && contrast(mustHex(t, string(p.Dim)), mustHex(t, "#000000")) < minDimContrast {
		t.Errorf("dim = %s, want the readable color8 or something as readable", p.Dim)
	}
}

func TestKittyBorderIsForegroundOverBackground(t *testing.T) {
	p := KittyPalette(map[string]string{"foreground": "#ffffff", "background": "#000000"})
	if p.Border != "#2e2e2e" { // 18% of 255
		t.Errorf("border = %s, want #2e2e2e", p.Border)
	}
}

func TestKittyMissingKeysFallBackToArbor(t *testing.T) {
	p := KittyPalette(map[string]string{"background": "#102030", "color2": "nonsense"})
	if p.BG != "#102030" {
		t.Errorf("BG = %s", p.BG)
	}
	a := ArborPalette
	if p.Text != a.Text || p.Accent != a.Accent || p.Working != a.Working || p.Done != a.Done || p.Killed != a.Killed || p.Needs != a.Needs || p.Selected != a.Selected {
		t.Errorf("missing keys did not fall back: %+v", p)
	}
	if p.Border != a.Border || p.Dim != a.Dim {
		t.Errorf("border and dim with no foreground should stay Arbor's: %+v", p)
	}
}

func TestKittyShortHexAndMissingFile(t *testing.T) {
	p := KittyPalette(map[string]string{"foreground": "#fff", "background": "#000"})
	if p.Text != "#ffffff" || p.BG != "#000000" {
		t.Errorf("short hex: %+v", p)
	}
	if _, err := LoadKittyPalette("testdata/nope.conf"); err == nil {
		t.Error("a missing file should be an error")
	}
}

func TestKittyThemePathEnvOverride(t *testing.T) {
	t.Setenv(KittyThemeEnv, "/tmp/x.conf")
	if KittyThemePath() != "/tmp/x.conf" {
		t.Error("the env variable should win")
	}
}

// ApplyTheme must reach the styles that were built from the palette at start.
func TestApplyThemeRebuildsDerivedStyles(t *testing.T) {
	old := CurrentPalette()
	defer ApplyTheme(old)
	p := ArborPalette
	p.Dim, p.Accent, p.Text, p.Done, p.Needs, p.Working, p.BG = "#010203", "#040506", "#070809", "#0a0b0c", "#0d0e0f", "#111213", "#141516"
	ApplyTheme(p)
	checks := map[string][2]any{
		"DimStyle":     {DimStyle.GetForeground(), p.Dim},
		"AccentStyle":  {AccentStyle.GetForeground(), p.Accent},
		"panelText":    {panelText.GetForeground(), p.Text},
		"doneStyle":    {doneStyle.GetForeground(), p.Done},
		"foldStyle":    {foldStyle.GetForeground(), p.Needs},
		"waiting":      {waitingStyle.GetForeground(), p.Needs},
		"userStyle":    {userStyle.GetForeground(), p.Working},
		"panelHead bg": {panelHead.GetBackground(), p.BG},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %v after ApplyTheme, want %v", name, c[0], c[1])
		}
	}
}

// Rendered output changes too, once colours are on (they are off in tests
// unless a profile is forced).
func TestApplyThemeChangesRenderedColour(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(old)
	saved := CurrentPalette()
	defer ApplyTheme(saved)
	ApplyTheme(ArborPalette)
	before := DimStyle.Render("hi")
	p := ArborPalette
	p.Dim = "#123456"
	ApplyTheme(p)
	after := DimStyle.Render("hi")
	if before == after {
		t.Fatalf("DimStyle renders the same after ApplyTheme: %q", after)
	}
	ApplyTheme(ArborPalette)
	if DimStyle.Render("hi") != before {
		t.Error("switching back to Arbor did not restore the look")
	}
}

// Every text colour must be readable on the background and on the selected
// row: the owner's black and grey theme, a dark one and two light ones.
func TestKittyPaletteIsReadableOnBackgroundAndSelectedRow(t *testing.T) {
	for _, f := range []string{"kitty-black-grey.conf", "kitty-ayu.conf", "kitty-solarized-light.conf", "kitty-gruvbox-light.conf"} {
		p, err := LoadKittyPalette("testdata/" + f)
		if err != nil {
			t.Fatal(err)
		}
		bg, sel := mustHex(t, string(p.BG)), mustHex(t, string(p.Selected))
		if sel == bg {
			t.Errorf("%s: the selected row is not visible against the background", f)
		}
		for name, c := range map[string]lipgloss.Color{"Text": p.Text, "Dim": p.Dim, "Accent": p.Accent, "Needs": p.Needs, "Working": p.Working, "Done": p.Done, "Killed": p.Killed} {
			floor := minDimContrast
			if name == "Text" {
				floor = minTextContrast
			}
			x := mustHex(t, string(c))
			if got := contrast(x, bg); got < floor {
				t.Errorf("%s: %s %s on the background is %.2f:1, floor %.1f", f, name, c, got, floor)
			}
			if got := contrast(x, sel); got < floor {
				t.Errorf("%s: %s %s on the selected row is %.2f:1, floor %.1f", f, name, c, got, floor)
			}
		}
		// The border stays visible but quiet.
		if got := contrast(mustHex(t, string(p.Border)), bg); got < 1.25 || got > 4 {
			t.Errorf("%s: border contrast %.2f is not visible-but-quiet", f, got)
		}
	}
}

// On light themes the accent keeps color3's hue and stays clearly coloured.
func TestKittyAccentKeepsItsHueOnLightThemes(t *testing.T) {
	hueSat := func(c rgb) (h, s float64) {
		mx, mn := math.Max(c[0], math.Max(c[1], c[2])), math.Min(c[0], math.Min(c[1], c[2]))
		d := mx - mn
		if mx == 0 || d == 0 {
			return 0, 0
		}
		switch mx {
		case c[0]:
			h = math.Mod((c[1]-c[2])/d, 6)
		case c[1]:
			h = (c[2]-c[0])/d + 2
		default:
			h = (c[0]-c[1])/d + 4
		}
		h *= 60
		if h < 0 {
			h += 360
		}
		return h, d / mx
	}
	for _, f := range []string{"kitty-solarized-light.conf", "kitty-gruvbox-light.conf"} {
		conf := ParseKitty(readFile(t, "testdata/"+f))
		p := KittyPalette(conf)
		h0, _ := hueSat(mustHex(t, conf["color3"]))
		h, s := hueSat(mustHex(t, string(p.Accent)))
		d := math.Abs(h - h0)
		if d > 180 {
			d = 360 - d
		}
		if d > 20 {
			t.Errorf("%s: accent %s hue %.0f, color3 hue %.0f (more than 20 degrees apart)", f, p.Accent, h, h0)
		}
		if s < 0.4 {
			t.Errorf("%s: accent %s is nearly grey (saturation %.2f)", f, p.Accent, s)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The selected row's name on a grey-on-black theme must be readable; the old
// mapping used selection_background, the same grey as the text.
func TestKittyGreyThemeSelectedRowNameIsReadable(t *testing.T) {
	p, _ := LoadKittyPalette("testdata/kitty-black-grey.conf")
	if got := contrast(mustHex(t, string(p.Text)), mustHex(t, string(p.Selected))); got < 4.5 {
		t.Errorf("selected row text contrast %.2f, want at least 4.5", got)
	}
}

func mustHex(t *testing.T, s string) rgb {
	t.Helper()
	c, ok := parseHex(s)
	if !ok {
		t.Fatalf("bad hex %q", s)
	}
	return c
}

// LoadKittyPalette reads the theme file at path and fits it to a Palette.
func LoadKittyPalette(path string) (Palette, error) {
	p, _, err := LoadKitty(path)
	return p, err
}
