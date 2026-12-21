package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// This file draws the Settings page. The page has six tabs (Agents, Theme,
// Alerts, Autopilot, MCP, Advanced). The left pane shows the current tab's
// name and its rows under faint section headings; the right pane starts with the tab strip and then shows the
// selected row: its name, its value, a short explanation in plain words and
// the keys that change it.

// SettingsRow is one row of the left list.
type SettingsRow struct {
	Text string
	Bad  bool   // draw a red mark in front: this row has a problem
	Dim  bool   // draw faint (a note, or something that is not set up)
	Head string // a heading drawn faint on the line above the row (it is not a row: the cursor skips it)
	Tag  string // a faint note after the text (the model), kept when the text has to be cut
	// Indent is how many spaces the text is moved in, so rows sit under their heading.
	Indent int
}

// SettingsList is everything the left pane of the Settings page needs.
type SettingsList struct {
	Heading string // the tab's name, drawn above the rows
	Rows    []SettingsRow
	Cursor  int // index into Rows, or -1 when the tab has no rows
	Width   int
	Height  int
}

// badMark is the red mark in front of a row that has a problem.
const badMark = "✗ "

// RenderSettingsList draws the heading and then the rows, scrolling so the
// cursor row stays visible.
func RenderSettingsList(l SettingsList) string {
	height := max(1, l.Height)
	var body []string // the lines under the tab heading, with the rows' own headings among them
	cursorLine := 0
	for i, row := range l.Rows {
		if row.Head != "" {
			if len(body) > 0 {
				body = append(body, "") // groups read apart without colour
			}
			body = append(body, panelDim.Render(ansi.Truncate(" "+OneLine(row.Head), l.Width, "…")))
		}
		if i == l.Cursor {
			cursorLine = len(body)
		}
		body = append(body, renderSettingsRow(row, i == l.Cursor, l.Width))
	}
	room := height
	if l.Heading != "" {
		room-- // the tab heading takes one line
	}
	start := 0
	if room > 0 && cursorLine >= room {
		start = cursorLine - room + 1
	}
	var out []string
	if l.Heading != "" {
		out = append(out, panelHead.Render(ansi.Truncate(" "+OneLine(l.Heading), l.Width, "…")))
	}
	for i := start; i < len(body) && len(out) < height; i++ {
		out = append(out, body[i])
	}
	return strings.Join(out, "\n")
}

// renderSettingsRow draws one row, cut to the width. The mark is kept when
// the text is cut, so a long row still shows that it has a problem.
func renderSettingsRow(row SettingsRow, selected bool, width int) string {
	mark := ""
	text := OneLine(row.Text)       // collapses runs of spaces, so the indent goes on after it
	if row.Indent > 0 && !row.Bad { // a red mark takes the place of the indent
		text = strings.Repeat(" ", row.Indent) + text
	}
	if row.Bad {
		mark = badMark
	}
	if row.Tag != "" {
		return panelTagRow(mark, text, OneLine(row.Tag), width, selected, row.Dim && !row.Bad)
	}
	return panelRow(mark, text, width, selected, row.Dim && !row.Bad)
}

// RenderSettingsTabStrip draws the tab names in a line: the current one in the
// accent colour, the others dim, cut to the width.
func RenderSettingsTabStrip(names []string, current, width int) string {
	words := make([]string, len(names))
	for i, name := range names {
		if i == current {
			words[i] = panelAccent.Bold(true).Render(name)
		} else {
			words[i] = panelDim.Render(name)
		}
	}
	line := panelText.Render(" ") + strings.Join(words, panelText.Render("  "))
	return ansi.Truncate(line, width, "")
}

// SettingsDetail is what the right pane of the Settings page shows.
type SettingsDetail struct {
	// Tabs and Current draw the tab strip at the top. Empty Tabs draws none.
	Tabs    []string
	Current int

	Title   string // the setting's full name
	Value   string // what it is set to now; empty leaves the line out
	Explain string // one paragraph in plain words
	// Problem is a reason this row does not work, drawn in red under the title.
	Problem string
	// Extra is more lines under the explanation (a role's header and the
	// first lines of its prompt).
	Extra []string
	Keys  string // the keys that change this setting
	// Input is the text box while a one-line setting is being edited. It is
	// empty when nothing is being edited.
	Input string
	// Question replaces the keys with a question such as "Delete? y/n".
	Question string
}

// RenderSettingsDetail draws the detail as the tab strip, a title, the value,
// the explanation and then either the text box (while editing), a question or
// the keys.
func RenderSettingsDetail(d SettingsDetail, width, height int) string {
	var lines []string
	if len(d.Tabs) > 0 {
		lines = append(lines, RenderSettingsTabStrip(d.Tabs, d.Current, width), "")
	}
	var parts []string
	fit := func(l ...panelLine) { parts = append(parts, panelFit(l, width, height)) }
	fit(panelLine{OneLine(d.Title), panelHead})
	if d.Value != "" {
		parts = append(parts, strings.Join(panelKV("Now: ", OneLine(d.Value), width), "\n"))
	}
	if d.Problem != "" {
		fit(panelLine{OneLine(d.Problem), panelBad})
	}
	if d.Explain != "" {
		fit(panelLine{"", panelText}, panelLine{d.Explain, panelText})
	}
	if len(d.Extra) > 0 {
		fit(panelLine{"", panelDim})
		for _, l := range d.Extra {
			fit(panelLine{OneLine(l), panelDim})
		}
	}
	fit(panelLine{"", panelDim})
	switch {
	case d.Input != "":
		parts = append(parts, d.Input)
		fit(panelLine{"↵ saves, Esc cancels", panelDim})
	case d.Question != "":
		fit(panelLine{d.Question, panelText})
	default:
		fit(panelLine{d.Keys, panelDim})
	}
	lines = append(lines, parts...)
	return cutToHeight(strings.Join(lines, "\n"), height)
}
