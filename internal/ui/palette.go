package ui

import "github.com/charmbracelet/lipgloss"

// A Palette is the ten colours Arbor draws with. The
// idea in plain words: every colour on screen comes from one of these ten
// slots, so swapping the palette restyles everything at once.
type Palette struct {
	BG, Border, Text, Dim, Accent  lipgloss.Color
	Needs, Working, Selected, Done lipgloss.Color
	Killed                         lipgloss.Color
}

// ArborPalette is Arbor's own look, the default.
var ArborPalette = Palette{
	BG:       "#141519",
	Border:   "#2c2e35",
	Text:     "#d8d5ce",
	Dim:      "#8f929a",
	Accent:   "#c89666",
	Needs:    "#f0915a",
	Working:  "#7aa7f5",
	Selected: "#262830",
	Done:     "#8fbf7f",
	Killed:   "#d4706a",
}

// themeNote is the one line the Theme row's detail shows when the kitty theme
// could not be used. It is set with SetThemeNote and read by ThemeNote, both
// on the bubbletea goroutine.
var themeNote string

// SetThemeNote sets the Theme row's one-line note ("" for none).
func SetThemeNote(s string) { themeNote = s }

// ThemeNote is the Theme row's one-line note, "" when there is none.
func ThemeNote() string { return themeNote }

func init() { rebuildStyles() }

// ApplyTheme makes p the palette in use: it sets the Theme* colours and
// rebuilds every style that was made from them, so nothing keeps the old
// colours. It must only run on the bubbletea Update goroutine, because View
// reads these variables on the same goroutine and nothing locks them.
func ApplyTheme(p Palette) {
	basePalette = p
	applyPalette()
}

// basePalette is the palette ApplyTheme was last given, before the accent
// colour of the Settings page is put over it; accentOverride is that colour
// ("" for none).
var (
	basePalette    = ArborPalette
	accentOverride lipgloss.Color
)

// SetAccent makes c (a hex colour, "" for the palette's own) the accent of
// every palette, whichever one is in use, and repaints the styles when it
// changed. Same goroutine rule as ApplyTheme.
func SetAccent(c string) {
	if lipgloss.Color(c) == accentOverride {
		return
	}
	accentOverride = lipgloss.Color(c)
	applyPalette()
}

// minAccentFit is the contrast the accent is held to against the background
// and the selected row: a colour below it is darkened (on a light background)
// or lightened (on a dark one) with its hue kept, the way a kitty theme's
// accent is, so the ">" and the tree of Home stay readable.
const minAccentFit = 3.0

// fitAccent is c made readable on p's background and selected row.
func fitAccent(c lipgloss.Color, p Palette) lipgloss.Color {
	a, ok1 := parseHex(string(c))
	bg, ok2 := parseHex(string(p.BG))
	if !ok1 || !ok2 {
		return c
	}
	sel, ok := parseHex(string(p.Selected))
	if !ok {
		sel = bg
	}
	fg, ok := parseHex(string(p.Text))
	if !ok {
		fg = a
	}
	return readable(a, fg, bg, sel, minAccentFit, true).color()
}

// minAccentContrast is the least contrast a typed accent may have against the
// theme background: below it the border and the selected bar would vanish.
const minAccentContrast = 2.5

// AccentVisible reports whether the hex colour c can be seen on the
// background in use. A background that is not a hex colour (none at all) is
// not checked.
func AccentVisible(c string) bool {
	a, ok1 := parseHex(c)
	b, ok2 := parseHex(string(ThemeBG))
	if !ok1 || !ok2 {
		return true
	}
	return contrast(a, b) >= minAccentContrast
}

// applyPalette sets the Theme* colours from basePalette with the accent
// override over it, and rebuilds the styles.
func applyPalette() {
	p := basePalette
	if accentOverride != "" {
		p.Accent = fitAccent(accentOverride, p)
	}
	ThemeBG, ThemeBorder, ThemeText, ThemeDim, ThemeAccent = p.BG, p.Border, p.Text, p.Dim, p.Accent
	ThemeNeeds, ThemeWorking, ThemeSelected, ThemeDone, ThemeKilled = p.Needs, p.Working, p.Selected, p.Done, p.Killed
	rebuildStyles()
}

// CurrentPalette is the palette in use now.
func CurrentPalette() Palette {
	return Palette{ThemeBG, ThemeBorder, ThemeText, ThemeDim, ThemeAccent, ThemeNeeds, ThemeWorking, ThemeSelected, ThemeDone, ThemeKilled}
}

// rebuildStyles builds every package-level style from the Theme* colours.
func rebuildStyles() {
	DimStyle = ThemeOn(ThemeDim)
	AccentStyle = ThemeOn(ThemeAccent)
	HeadingStyle = ThemeOn(ThemeText).Bold(true)

	colorFold = ThemeNeeds
	doneStyle = ThemeOn(ThemeDone)
	killedStyle = ThemeOn(ThemeKilled)
	userStyle = ThemeOn(ThemeWorking).Bold(true)
	foldStyle = ThemeOn(colorFold).Bold(true)

	panelText = ThemeOn(ThemeText)
	panelDim = ThemeOn(ThemeDim)
	panelAccent = ThemeOn(ThemeAccent)
	panelBad = ThemeOn(ThemeKilled)
	panelHead = HeadingStyle.Background(ThemeBG)

	waitingStyle = ThemeOn(colorFold)
}
