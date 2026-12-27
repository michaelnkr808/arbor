package ui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// This file draws the hint line and the key list.
//
// The idea in plain words: the hint line is one faint row under the two panes
// that names the few keys working on the row you are on. "?" opens the whole
// list of keys for the view you are in, and nothing from other views.

// Hint is one key and what it does, as a hint line names it: Key "Esc",
// Action "back". Code passes hints around in this form, so nothing ever has to
// cut a drawn line back into keys and words.
type Hint struct {
	Key    string
	Action string
}

// NewHint reads a hint spelled the way the key table and the hint lines in the
// code write it, "key action words": the first word is the key, the rest is
// what it does.
func NewHint(text string) Hint {
	key, action, _ := strings.Cut(strings.TrimSpace(text), " ")
	return Hint{Key: key, Action: strings.Join(strings.Fields(action), " ")}
}

// Hints is NewHint for several hints at once.
func Hints(texts ...string) []Hint {
	out := make([]Hint, len(texts))
	for i, t := range texts {
		out[i] = NewHint(t)
	}
	return out
}

// Text is the hint spelled out ("Esc back"); the tests read it.
func (h Hint) Text() string { return strings.TrimSpace(h.Key + " " + h.Action) }

// The pop-up panels (the ? list, the project switcher, the
// agent and review pickers) share one look with the one
// screen: a rounded box on the theme background with the title in its top
// border, the selected row on the selected background with the amber bar, dim
// secondary text and a hint line at the bottom. The helpers below build one.

// popupSide is the columns the box adds beyond the text: the text sits one
// column in from each side.
const popupSide = 2

// popupInner is the inner width of a pop-up whose text is contentW wide.
func popupInner(contentW int) int { return contentW + popupSide }

// popLine puts one line of styled text inside the box: one column in, padded
// to the inner width on the theme background, cut if it is too long.
func popLine(text string, innerW int) string {
	return ThemePad(" "+ansi.Truncate(text, max(1, innerW-popupSide), "…"), innerW, "")
}

// popSpan is a piece of a row in its own colour.
type popSpan struct {
	Text string
	FG   lipgloss.Color
}

// popRow draws one list row of the box. Plain text in the normal colour is a
// ThemeRow; a row with coloured pieces is the same row built from spans (the
// selected background and the amber bar, the pieces on top of it).
func popRow(innerW int, selected bool, spans ...popSpan) string {
	if len(spans) == 1 && spans[0].FG == ThemeText {
		return ThemeRow(spans[0].Text, innerW, selected)
	}
	bg, margin := rowLook(selected)
	line := margin
	for _, sp := range spans {
		line += lipgloss.NewStyle().Foreground(sp.FG).Background(bg).Render(sp.Text)
	}
	return ThemePad(ansi.Truncate(line, innerW, "…"), innerW, bg)
}

// popupWrap wraps text to the text width and draws each line in a colour.
func popupWrap(text string, contentW, innerW int, fg lipgloss.Color) []string {
	var out []string
	for _, l := range strings.Split(ansi.Wrap(text, max(1, contentW), ""), "\n") {
		out = append(out, popLine(ThemeOn(fg).Render(l), innerW))
	}
	return out
}

// popupPlace draws lines in a box titled title and centres it in a width x
// height window, on the theme background.
func popupPlace(title string, lines []string, innerW, width, height int) string {
	return popupPlaceAt(lipgloss.Center, title, lines, innerW, width, height)
}

// popupPlaceAt is popupPlace with the box at a vertical position: a page puts
// it at the top, under its title line, as every other page does.
func popupPlaceAt(vertical lipgloss.Position, title string, lines []string, innerW, width, height int) string {
	box := ThemeBox(lines, innerW, title, true)
	if vertical == lipgloss.Top {
		box = "\n" + box // one row of margin under the page's title line
	}
	placed := lipgloss.Place(width, height, lipgloss.Center, vertical, box,
		lipgloss.WithWhitespaceBackground(ThemeBG))
	// lipgloss pads the rows above and below with plain spaces; put those on the
	// theme background too.
	rows := strings.Split(placed, "\n")
	blank := ThemeOn(ThemeText).Render(strings.Repeat(" ", width))
	for i, l := range rows {
		if !strings.Contains(l, "\x1b") && strings.TrimSpace(l) == "" {
			rows[i] = blank
		}
	}
	return clampView(strings.Join(rows, "\n"), width, height)
}

// HelpKey is one line of the key list: the keys and what they do.
type HelpKey struct {
	Keys  string
	Does  string
	Group string
}

// HelpView is the key list of one view.
type HelpView struct {
	Title string
	Keys  []HelpKey
	// EscBack is true when Esc goes back to Home (the list was opened from
	// there): its hint says "Esc back" instead of "Esc close".
	EscBack bool
	// Scroll is the first line shown when the list is longer than the window.
	Scroll int
	Legend string
}

// escCloseOrBack is a pop-up's Esc hint: "Esc back" when Esc goes back to
// Home, "Esc close" otherwise.
func escCloseOrBack(back bool) string {
	if back {
		return "Esc back"
	}
	return "Esc close"
}

// helpKeyMax is the widest the key column gets: a longer key list ("a e d h x
// < > g") wraps inside it, so the descriptions get the room. A single long key
// word (":specialist") widens it, so no word is ever split.
const helpKeyMax = 10

// helpLines is the key list laid out for a window width: one entry per line.
// Keys and descriptions wrap in their own columns, so nothing is cut at any
// width; the list scrolls instead (RenderHelp). It also returns the width of
// the box's text.
func helpLines(v HelpView, width int) (rows []string, contentW int) {
	contentW = max(1, min(70, width-6))
	keyW, need, word := 0, 0, 0
	for _, k := range v.Keys {
		keyW = max(keyW, ansi.StringWidth(k.Keys))
		need = max(need, ansi.StringWidth(k.Does))
		for _, w := range strings.Fields(k.Keys) {
			word = max(word, ansi.StringWidth(w)) // a key is wrapped at spaces, never inside a word
		}
	}
	keyW = max(word, min(keyW, helpKeyMax, max(1, contentW/2)))
	contentW = max(contentW, min(keyW+2+need, width-6))
	doesW := max(1, contentW-keyW-2)
	group := ""
	for _, k := range v.Keys {
		if k.Group != "" && k.Group != group {
			if len(rows) > 0 {
				rows = append(rows, "")
			}
			rows = append(rows, ThemeOn(ThemeText).Bold(true).Render(k.Group))
		}
		group = k.Group
		keys, does := WrapText(k.Keys, keyW), WrapText(k.Does, doesW)
		for j := 0; j < max(len(keys), len(does)); j++ {
			keyCell, d := "", ""
			if j < len(keys) {
				keyCell = keys[j]
			}
			if j < len(does) {
				d = does[j]
			}
			keyCell += strings.Repeat(" ", max(0, keyW-ansi.StringWidth(keyCell)))
			rows = append(rows, ThemeOn(ThemeAccent).Render(keyCell)+ThemeOn(ThemeText).Render("  ")+ThemeOn(ThemeDim).Render(d))
		}
	}
	return rows, contentW
}

// helpRoom is how many key lines the box shows at a window height.
func helpRoom(v HelpView, height int) int {
	if v.Legend != "" {
		return max(1, height-7-strings.Count(v.Legend, "\n"))
	}
	return max(1, height-6)
}

// HelpMaxScroll is the furthest the key list can be scrolled in a window: the
// first line of its last screenful.
func HelpMaxScroll(v HelpView, width, height int) int {
	rows, _ := helpLines(v, width)
	return max(0, len(rows)-helpRoom(v, height))
}

// RenderHelp draws the key list of one view, centred. A list longer than the
// window scrolls (HelpView.Scroll is its first line).
func RenderHelp(v HelpView, width, height int) string {
	rows, contentW := helpLines(v, width)
	innerW := popupInner(contentW)
	room := helpRoom(v, height)
	hints := Hints(escCloseOrBack(v.EscBack), "? close")
	var lines []string
	if len(rows) <= room {
		for _, r := range rows {
			lines = append(lines, popLine(r, innerW))
		}
	} else {
		start := min(max(v.Scroll, 0), len(rows)-room)
		for _, r := range rows[start : start+room] {
			lines = append(lines, popLine(r, innerW))
		}
		where := strconv.Itoa(100*(start+room)/len(rows)) + "%"
		switch {
		case start == 0:
			where = "top"
		case start+room >= len(rows):
			where = "end"
		}
		hints = append(hints, Hint{Key: where}, Hint{Key: "j/k", Action: "scroll"})
	}
	if v.Legend != "" {
		for _, l := range strings.Split(v.Legend, "\n") {
			lines = append(lines, popLine(l, innerW))
		}
	}
	lines = append(lines, popLine("", innerW), ThemeHint(innerW, hints))
	return popupPlace("Keys in "+v.Title, lines, innerW, width, height)
}
