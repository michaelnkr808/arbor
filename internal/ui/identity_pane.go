package ui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// This file draws the right pane of the Identities page.
//
// The idea in plain words: the page tells you who an identity is in a few
// readable lines (its name, what it runs on, whether it asks before it acts,
// the first lines of its prompt) and keeps its keys in one line at the very
// bottom of the pane, wherever the lines above end.

// PageStyle is how one line of an identity's summary is drawn.
type PageStyle int

// The styles of a summary line.
const (
	PageText PageStyle = iota // the normal colour
	PageDim                   // faint
	PageBad                   // the problem colour
	PageHead                  // a heading (the identity's name)
)

// PageLine is one line of the summary. Label, when there is one, is drawn
// faint in front of Text ("Permissions:"). A line is wrapped to the pane, never
// cut. An empty PageLine is a blank line.
type PageLine struct {
	Label string
	Text  string
	Style PageStyle
	Vital bool
}

// IdentityDetail is what the right pane of the Identities page shows.
type IdentityDetail struct {
	Lines []PageLine
	// Prompt is the first lines of the prompt, wrapped to the pane and cut
	// after PromptRows wrapped lines; PromptHint is the faint line after them.
	Prompt     []string
	PromptRows int
	PromptHint string
	// Keys is the keys line at the bottom, one group per key ("↵ edit"). A
	// narrow pane wraps between groups, never inside one.
	Keys []string
	// Input is the text box while one is open; Question replaces the keys.
	Input    string
	Question string
	Focus    int
	MoreHint string
}

// pageStyle is the lipgloss style of a PageStyle.
func pageStyle(s PageStyle) lipgloss.Style {
	switch s {
	case PageDim:
		return panelDim
	case PageBad:
		return panelBad
	case PageHead:
		return panelHead
	case PageText:
		// the normal colour, below
	}
	return panelText
}

// renderPageLine draws a line wrapped to the width.
func renderPageLine(l PageLine, width int) []string {
	if l.Label == "" && l.Text == "" {
		return []string{""}
	}
	label := ""
	if l.Label != "" {
		label = l.Label + " "
	}
	style := pageStyle(l.Style)
	var out []string
	for i, part := range wrapPlain(label+l.Text, max(1, width)) {
		if i == 0 && label != "" && strings.HasPrefix(part, label) {
			out = append(out, panelDim.Render(label)+style.Render(strings.TrimPrefix(part, label)))
			continue
		}
		out = append(out, style.Render(part))
	}
	return out
}

// keysLines packs the key groups into lines of at most width cells, two
// spaces apart, never breaking a group.
func keysLines(groups []string, width int) []string {
	var lines []string
	cur := ""
	for _, g := range groups {
		switch {
		case cur == "":
			cur = g
		case ansi.StringWidth(cur)+2+ansi.StringWidth(g) <= width:
			cur += "  " + g
		default:
			lines = append(lines, cur)
			cur = g
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

func pageRows(lines []PageLine, width int) int {
	n := 0
	for _, l := range lines {
		n += len(renderPageLine(l, width))
	}
	return n
}

func vitalFirst(d IdentityDetail, width, room int) []PageLine {
	last := -1
	var before, vital []PageLine
	for i, l := range d.Lines {
		if l.Vital {
			last, vital = i, append(vital, l)
		}
	}
	if last < 0 || pageRows(d.Lines[:last+1], width) <= room {
		return d.Lines
	}
	for _, l := range d.Lines[:last] {
		if !l.Vital && l.Label+l.Text != "" {
			before = append(before, l)
		}
	}
	for pageRows(before, width)+pageRows(vital, width) > room {
		i := slices.IndexFunc(before, func(l PageLine) bool { return l.Style != PageBad })
		if i < 0 {
			break
		}
		before = slices.Delete(before, i, i+1)
	}
	if pageRows(before, width)+pageRows(vital, width) <= room {
		return slices.Concat(before, vital, d.Lines[last+1:])
	}
	more := func(n int) PageLine {
		return PageLine{Text: "↓ " + strconv.Itoa(n) + " more, " + d.MoreHint, Style: PageDim}
	}
	out := before
	for i, l := range vital {
		next := append(slices.Clone(out), l)
		if left := len(vital) - i - 1; left > 0 && pageRows(append(slices.Clone(next), more(left)), width) > room || left == 0 && pageRows(next, width) > room {
			return append(out, more(len(vital)-i))
		}
		out = next
	}
	return out
}

// RenderIdentityDetail draws the summary from the top and the keys line (or the
// question, or the text box) at the bottom of the pane. If the pane is too
// short the lowest summary lines are the ones that go.
func RenderIdentityDetail(d IdentityDetail, width, height int) string {
	width = max(1, width)
	footer := []string{""}
	switch {
	case d.Input != "":
		footer = append(footer, d.Input, panelDim.Render("↵ saves, Esc cancels"))
	case d.Question != "":
		for _, r := range wrapPlain(d.Question, width) {
			footer = append(footer, panelText.Render(r))
		}
	default:
		for _, r := range keysLines(d.Keys, width) {
			footer = append(footer, panelDim.Render(r))
		}
	}
	room := max(1, height-len(footer))
	var body []string
	focusEnd := 0
	for i, l := range vitalFirst(d, width, room) {
		body = append(body, renderPageLine(l, width)...)
		if i == d.Focus {
			focusEnd = len(body)
		}
	}
	if len(d.Prompt) > 0 || d.PromptHint != "" {
		// The prompt fills what is left of the pane, then the hint.
		left := room - len(body) - 1 // the blank line before the prompt
		if d.PromptHint != "" {
			left--
		}
		var rows []string
		for _, line := range d.Prompt {
			rows = append(rows, wrapPlain(OneLine(line), width)...)
		}
		if d.PromptRows > 0 && len(rows) > d.PromptRows {
			rows = rows[:d.PromptRows]
		}
		if len(rows) > left {
			rows = rows[:max(left, 0)]
		}
		body = append(body, "")
		for _, r := range rows {
			body = append(body, panelText.Render(r))
		}
		if d.PromptHint != "" {
			body = append(body, panelDim.Render(d.PromptHint))
		}
	}
	if len(body) > room {
		body = body[max(0, focusEnd-room):]
		body = body[:room]
	}
	for len(body) < room {
		body = append(body, "")
	}
	return cutToHeight(strings.Join(append(body, footer...), "\n"), height)
}
