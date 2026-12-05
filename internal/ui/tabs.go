package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The panels opened from ":" (Settings, Identities, usage) draw on
// the theme background like the one screen, so every piece of their text is
// styled with it: a plain string would leave the terminal's own background
// showing between the styled parts.
var (
	panelText   lipgloss.Style
	panelDim    lipgloss.Style
	panelAccent lipgloss.Style
	panelBad    lipgloss.Style
	panelHead   lipgloss.Style
)

// PanelText styles a piece of text for a panel in the normal colour, on the
// theme background.
func PanelText(s string) string { return panelText.Render(s) }

// PanelDim styles a piece of text for a panel in the secondary (dim) colour.
func PanelDim(s string) string { return panelDim.Render(s) }

// PanelHead styles a piece of text for a panel as a heading.
func PanelHead(s string) string { return panelHead.Render(s) }

// panelLine is one line of a panel's detail: its plain text and how to draw it.
type panelLine struct {
	text  string
	style lipgloss.Style
}

// panelFit wraps each line to the width (plain text first, so a wrapped line
// keeps its colour), styles every wrapped line and keeps the first height.
func panelFit(lines []panelLine, width, height int) string {
	var out []string
	for _, l := range lines {
		if l.text == "" {
			out = append(out, "")
			continue
		}
		for _, part := range strings.Split(ansi.Wrap(l.text, max(1, width), ""), "\n") {
			out = append(out, l.style.Render(part))
		}
	}
	if len(out) > height {
		out = out[:max(1, height)]
	}
	return strings.Join(out, "\n")
}

// cutToHeight keeps the first height lines of text (at least one).
func cutToHeight(text string, height int) string {
	lines := strings.Split(text, "\n")
	return strings.Join(lines[:min(len(lines), max(1, height))], "\n")
}

// panelKV draws "label value" as a dim label and a normal value, wrapped to the
// width. The label stays on the first line.
func panelKV(label, value string, width int) []string {
	parts := strings.Split(ansi.Wrap(label+value, max(1, width), ""), "\n")
	for i, p := range parts {
		if i == 0 && strings.HasPrefix(p, label) {
			parts[i] = panelDim.Render(label) + panelText.Render(strings.TrimPrefix(p, label))
			continue
		}
		parts[i] = panelText.Render(p)
	}
	return parts
}

// panelRow draws one list row of a panel: the selected one has the selected
// background and the amber bar, like the one screen's list. mark (a problem's
// "✗ ") is drawn in the problem colour in front of the text; dim draws the text
// as secondary.
func panelRow(mark, text string, width int, selected, dim bool) string {
	if mark == "" && !dim {
		return ThemeRow(text, width, selected)
	}
	bg, margin := rowLook(selected)
	fg := ThemeText
	if dim {
		fg = ThemeDim
	}
	room := max(0, width-1)
	body := ""
	if mark != "" {
		body = lipgloss.NewStyle().Foreground(ThemeKilled).Background(bg).Render(ansi.Truncate(mark, room, ""))
		room -= ansi.StringWidth(mark)
	}
	body += lipgloss.NewStyle().Foreground(fg).Background(bg).Render(ansi.Truncate(text, max(0, room), "…"))
	return ThemePad(margin+body, width, bg)
}

// panelTagRow is panelRow with a faint tag after the text (the model of an
// identity). When the row is too narrow the text gives way first, and the tag
// goes only when the text would be left with less than a few letters.
func panelTagRow(mark, text, tag string, width int, selected, dim bool) string {
	bg, margin := rowLook(selected)
	room := max(0, width-1)
	body := ""
	if mark != "" {
		body = lipgloss.NewStyle().Foreground(ThemeKilled).Background(bg).Render(ansi.Truncate(mark, room, ""))
		room -= ansi.StringWidth(mark)
	}
	const gap = "  "
	tagW := ansi.StringWidth(gap) + ansi.StringWidth(tag)
	if ansi.StringWidth(text)+tagW > room {
		if room-tagW >= 8 {
			text = ansi.Truncate(text, room-tagW, "…")
		} else {
			tag = ""
			text = ansi.Truncate(text, max(0, room), "…")
		}
	}
	fg := ThemeText
	if dim {
		fg = ThemeDim
	}
	body += lipgloss.NewStyle().Foreground(fg).Background(bg).Render(text)
	if tag != "" {
		body += lipgloss.NewStyle().Foreground(ThemeDim).Background(bg).Render(gap + tag)
	}
	return ThemePad(margin+body, width, bg)
}

// NewInput makes a one-line text box in the theme's colours with a still amber
// block for a cursor. The cursor is in static mode, so it never blinks, and
// Focus and Blur put it on and take it off whatever order they are called in.
// A focused cursor is drawn by the library as Style reversed, which is why
// Style has the accent as its foreground: reversed, that is an amber block with
// the dark theme colour as the letter under it.
func NewInput() textinput.Model {
	in := textinput.New()
	in.PromptStyle = panelAccent
	in.TextStyle = panelText
	in.PlaceholderStyle = panelDim
	in.Cursor.SetMode(cursor.CursorStatic)
	in.Cursor.Style = lipgloss.NewStyle().Foreground(ThemeAccent).Background(ThemeBG)
	in.Cursor.TextStyle = panelText // an unfocused box shows its text with no cursor
	return in
}
