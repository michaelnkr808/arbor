package ui

import (
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// This file is Arbor's look, in one place. The one screen (the agents list) is
// the reference: a near-black background, soft borders, one amber accent, a
// selected row with an amber bar in the margin, and a dim hint line below.
// Every view and panel takes its colours and its box drawing from here.

// The palette. These are the colours in use right now: they
// start as ArborPalette and ApplyTheme (palette.go) swaps them, from the
// bubbletea Update goroutine only.
var (
	ThemeBG       = ArborPalette.BG       // background
	ThemeBorder   = ArborPalette.Border   // unfocused border, rules
	ThemeText     = ArborPalette.Text     // normal text
	ThemeDim      = ArborPalette.Dim      // secondary text
	ThemeAccent   = ArborPalette.Accent   // focus, keys, letters
	ThemeNeeds    = ArborPalette.Needs    // needs you, warnings, folds
	ThemeWorking  = ArborPalette.Working  // working
	ThemeSelected = ArborPalette.Selected // the selected row's background
	ThemeDone     = ArborPalette.Done     // done, success
	ThemeKilled   = ArborPalette.Killed   // killed, failed
)

type programColour struct {
	own, term lipgloss.Color
	plain     bool
}

var programColours = map[string]programColour{
	programs.IDClaudeCode:  {own: "#d97757", term: "166"},
	programs.IDCodex:       {own: "#c4c9d4", term: "250"},
	programs.IDAntigravity: {own: "#6c9ef8", term: "4"},
	programs.IDGrok:        {plain: true},
	programs.IDMuse:        {plain: true},
	programs.IDOpenCode:    {plain: true},
}

func ProgramColour(id string) lipgloss.Color {
	c, ok := programColours[id]
	if !ok || c.plain {
		return ThemeText
	}
	if ThemeBG == "" {
		return c.term
	}
	own, ok1 := parseHex(string(c.own))
	bg, ok2 := parseHex(string(ThemeBG))
	if !ok1 || !ok2 {
		return c.own
	}
	sel, ok := parseHex(string(ThemeSelected))
	if !ok {
		sel = bg
	}
	fg, ok := parseHex(string(ThemeText))
	if !ok {
		fg = own
	}
	return readable(own, fg, bg, sel, minDimContrast, true).color()
}

var programLetters atomic.Bool

func SetProgramLetters(on bool) { programLetters.Store(on) }

type ProgramBadge struct {
	ID, Mark, Letter, Name, Nick string
}

func (b ProgramBadge) Sign() string {
	if programLetters.Load() && b.Letter != "" {
		return b.Letter
	}
	if logo := logoToken(b.ID); logo != "" && b.Mark != "" {
		return logo
	}
	return b.Mark
}

func ProgramLegend(badges []ProgramBadge) string {
	var parts []string
	for _, b := range badges {
		if b.Sign() != "" {
			parts = append(parts, ThemeOn(ProgramColour(b.ID)).Render(b.Sign())+ThemeOn(ThemeDim).Render(" "+b.Name))
		}
	}
	return strings.Join(parts, ThemeOn(ThemeDim).Render("  "))
}

// Ready-made styles. DimStyle and AccentStyle are plain foreground colours;
// HeadingStyle is a section heading like the list's project names. They are
// built from the palette by rebuildStyles, which runs again on ApplyTheme.
var (
	DimStyle     lipgloss.Style
	AccentStyle  lipgloss.Style
	HeadingStyle lipgloss.Style
)

// ThemeOn is a foreground colour on the theme background.
func ThemeOn(fg lipgloss.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(fg).Background(ThemeBG)
}

// ThemePad pads already-styled text to width on the theme background; bg is the
// padding's background ("" for the theme's own). Longer text is cut. A row
// drawn on selectedReverse (rowLook) comes out in reverse video as a whole.
func ThemePad(text string, width int, bg lipgloss.Color) string {
	fill := lipgloss.NewStyle().Background(ThemeBG)
	if bg != "" {
		fill = lipgloss.NewStyle().Background(bg)
	}
	if gap := width - ansi.StringWidth(text); gap > 0 {
		text += fill.Render(strings.Repeat(" ", gap))
	}
	text = ansi.Truncate(text, width, "")
	if bg == selectedReverse {
		text = reverseLine(text)
	}
	return text
}

// selectedReverse is the "background" rowLook gives the selected row when the
// palette has no selected colour (NoBackgroundPalette): as a colour it draws
// nothing (lipgloss ignores a name that is not a colour), and ThemePad turns
// the finished row into reverse video, so the row stands out plainly on a dark
// or a light terminal without a background colour of Arbor's choosing.
const selectedReverse lipgloss.Color = "reverse"

// reverseLine draws an already-styled line in reverse video: reverse is put
// at its start and again after every reset inside it (see paintLine). On a
// terminal without colour the line is left as it is.
func reverseLine(line string) string {
	open := sgrOpen(lipgloss.NewStyle().Reverse(true))
	if open == "" {
		return line
	}
	line = strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+open)
	line = strings.ReplaceAll(line, "\x1b[m", "\x1b[m"+open)
	return open + line + "\x1b[0m"
}

// rowLook is how a list row starts: the background of the whole row and the
// margin cell. Selected: the selected background and the accent bar "▎" in the
// margin column (with no selected colour in the palette, selectedReverse: the
// row is drawn in reverse video). Not selected: a blank margin on the theme
// background.
func rowLook(selected bool) (bg lipgloss.Color, margin string) {
	if selected {
		bg := ThemeSelected
		if bg == "" {
			bg = selectedReverse
		}
		return bg, lipgloss.NewStyle().Foreground(ThemeAccent).Background(bg).Render("▎")
	}
	return ThemeBG, lipgloss.NewStyle().Background(ThemeBG).Render(" ")
}

// ThemeRow draws one list row of exactly width columns from plain text (no
// colour codes), with the look of rowLook.
func ThemeRow(text string, width int, selected bool) string {
	bg, margin := rowLook(selected)
	body := lipgloss.NewStyle().Foreground(ThemeText).Background(bg).Render(ansi.Truncate(text, max(0, width-1), "…"))
	return ThemePad(margin+body, width, bg)
}

// ThemeBox draws lines (each already innerW columns wide) in a rounded box with
// the title set into the top border. The border is the accent colour when
// focused, the quiet border colour otherwise.
func ThemeBox(lines []string, innerW int, title string, focused bool) string {
	return ThemeBoxFigure(lines, innerW, title, "", false, focused)
}

// ThemeBoxFigure is ThemeBox with a small figure at the right end of the top
// border. warn colours the figure as a warning. The caller has checked that
// the title and the figure fit side by side.
func ThemeBoxFigure(lines []string, innerW int, title, figure string, warn, focused bool) string {
	bc := ThemeBorder
	if focused {
		bc = ThemeAccent
	}
	border := ThemeOn(bc)
	titleText, figureText := "", ""
	if title != "" {
		titleText = " " + SegmentCut(title, max(1, innerW-3)) + " "
	}
	figStyle := ThemeOn(ThemeDim)
	if warn {
		figStyle = ThemeOn(ThemeNeeds)
	}
	tail := ""
	if figure != "" {
		figureText = " " + figure + " "
		tail = border.Render("─")
	}
	dashes := max(0, innerW-ansi.StringWidth(titleText)-ansi.StringWidth(figureText)-ansi.StringWidth(tail))
	top := border.Render("╭") + styleTitle(titleText) +
		border.Render(strings.Repeat("─", dashes)) + figStyle.Render(figureText) + tail + border.Render("╮")
	out := []string{top}
	for _, l := range lines {
		out = append(out, border.Render("│")+l+border.Render("│"))
	}
	out = append(out, border.Render("╰"+strings.Repeat("─", innerW)+"╯"))
	return strings.Join(out, "\n")
}

// hintFrag draws one hint: the key in the accent colour, the action dim (a
// single capital letter among its words, an agent letter, stays accent), all on
// the theme background. A hint with no key draws as "".
func hintFrag(h Hint) string {
	if h.Key == "" {
		return ""
	}
	accent, dim := ThemeOn(ThemeAccent), ThemeOn(ThemeDim)
	out := accent.Render(h.Key)
	for _, w := range strings.Fields(h.Action) {
		style := dim
		if r := []rune(w); len(r) == 1 && unicode.IsUpper(r[0]) {
			style = accent
		}
		out += dim.Render(" ") + style.Render(w)
	}
	return out
}

// hintFrags draws each hint with hintFrag, leaving out the empty ones.
func hintFrags(hints []Hint) []string {
	var frags []string
	for _, h := range hints {
		if f := hintFrag(h); f != "" {
			frags = append(frags, f)
		}
	}
	return frags
}

// joinSegments puts the one screen's gap between already-drawn pieces of a
// bottom or hint line.
func joinSegments(segs []string) string {
	return strings.Join(segs, ThemeOn(ThemeDim).Render(oneBarSep))
}

// ThemeHint draws a hint line: one leading space, the hints separated by the
// one screen's gap, padded to width and cut if it does not fit. All of it is on
// the theme background.
func ThemeHint(width int, hints []Hint) string {
	line := ansi.Truncate(ThemeOn(ThemeDim).Render(" ")+joinSegments(hintFrags(hints)), width, "…")
	return ThemePad(line, width, "")
}

// sgrOpen is the escape sequence a style writes before its text ("" when the
// terminal has no colour, which is how the tests run).
func sgrOpen(st lipgloss.Style) string {
	r := st.Render("x")
	if i := strings.Index(r, "x"); i > 0 {
		return r[:i]
	}
	return ""
}

// themeOpen is the escape sequence for the theme's text colour on its
// background, "" on a terminal without colour.
func themeOpen() string { return sgrOpen(ThemeOn(ThemeText)) }

// paintLine puts the theme colours on one line: at its start and again after
// every reset inside it (a piece with its own style ends in a reset, which
// would otherwise leave the terminal's own colours showing). It then pads the
// line with theme-coloured spaces to width (0: not padded). open is the
// sequence from themeOpen.
//
// lipgloss ends every styled piece with "\x1b[0m"; the shorter "\x1b[m" is
// handled too. Nothing in Arbor draws a reset of only the foreground or only
// the background ("\x1b[39m", "\x1b[49m"), so those are not looked for.
func paintLine(line string, width int, open string) string {
	gap := strings.Repeat(" ", max(0, width-ansi.StringWidth(line)))
	if open == "" {
		return line + gap
	}
	line = strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+open)
	line = strings.ReplaceAll(line, "\x1b[m", "\x1b[m"+open)
	return open + line + gap + "\x1b[0m"
}

// ThemeBase is the safety net under every view: whatever was drawn without
// colours of its own ends up on the theme background in the normal text
// colour, never the terminal's own. Every line goes through paintLine. On a
// terminal without colour the text is returned as it is.
func ThemeBase(s string, width int) string {
	open := themeOpen()
	if open == "" {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = paintLine(l, width, open)
	}
	return strings.Join(lines, "\n")
}

// PaintPane puts a block of text on the theme's dark background and normal
// text colour: exactly height lines of exactly width columns, longer lines cut,
// shorter ones padded (see paintLine).
func PaintPane(content string, width, height int) string {
	open := themeOpen()
	lines := strings.Split(content, "\n")
	out := make([]string, max(0, height))
	for i := range out {
		line := ""
		if i < len(lines) {
			line = ansi.Truncate(lines[i], width, "")
		}
		out[i] = paintLine(line, width, open)
	}
	return strings.Join(out, "\n")
}
