package ui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// OneDetail is what the right pane shows about the agent under the cursor while
// nothing is shown beside Arbor: its name, its latest recap in full, and its
// recent handoffs. Lines are "← from X: summary" or "→ to Y: summary" with an age.
type OneDetail struct {
	Name            string
	Recap, RecapAge string
	Stale           bool // a prompt of yours came after the recap
	// ExtraFlags are the owner's extra flags it was started with, "" for none.
	ExtraFlags string
	Model      string
	Usage      string
	Program    string
	In, Out    []OneDetailLine
	Note       string
	Held       string
	Enter      string
	// MCP are the lines about the MCP servers the agent was handed
	// (agentsview MCPLinesOf), empty for an agent with none to tell.
	MCP []string
}

// OneDetailLine is one handoff of a OneDetail.
type OneDetailLine struct{ Text, Age string }

// RenderOneDetail draws the detail into exactly height lines of width columns:
// name, recap (wrapped), handoffs, then one dim line with the key that matters.
func RenderOneDetail(d OneDetail, width, height int) []string {
	var lines []string
	text, dim, accent := ThemeOn(ThemeText), ThemeOn(ThemeDim), ThemeOn(ThemeAccent)
	room := max(1, width-2)
	blank := func() { lines = append(lines, ThemePad("", width, "")) }
	put := func(s string) { lines = append(lines, ThemePad(ansi.Truncate(s, width, "…"), width, "")) }
	wrap := func(style lipgloss.Style, s string) {
		for _, l := range WrapText(s, room) {
			put(style.Render(" " + l))
		}
	}
	blank()
	switch logo := ProgramLogo(d.Program); {
	case d.Name == "":
	case logo != "" && room >= 8:
		put(accent.Render(" " + logo + " " + MiddleCut(d.Name, room-3)))
	default:
		put(accent.Render(" " + MiddleCut(d.Name, room)))
	}
	if d.Model != "" {
		wrap(dim, "Model: "+OneLine(d.Model))
	}
	if d.Usage != "" {
		wrap(dim, "Used: "+OneLine(d.Usage))
	}
	if d.ExtraFlags != "" {
		wrap(dim, "Extra flags: "+d.ExtraFlags)
	}
	if d.Held != "" {
		blank()
		wrap(text, d.Held)
	}
	if d.Note != "" {
		blank()
		wrap(text, d.Note)
	}
	if len(d.MCP) > 0 {
		blank()
		for _, l := range d.MCP {
			wrap(dim, l)
		}
	}
	if d.Recap != "" {
		blank()
		head := "Latest recap"
		if d.RecapAge != "" {
			head += " · " + d.RecapAge
		}
		if d.Stale {
			head += " · stale, you have prompted it since"
		}
		put(dim.Render(" " + head))
		body := text
		if d.Stale {
			body = dim
		}
		wrap(body, d.Recap)
	}
	group := func(title string, ls []OneDetailLine) {
		if len(ls) == 0 {
			return
		}
		blank()
		put(dim.Render(" " + title))
		for _, l := range ls {
			s := l.Text
			if l.Age != "" {
				s += " · " + l.Age
			}
			wrap(text, s)
		}
	}
	group("Handed to it", d.In)
	group("Handed on", d.Out)
	if len(lines) > height-2 {
		lines = lines[:max(0, height-2)]
	}
	for len(lines) < height-1 {
		blank()
	}
	enter := "open it"
	if d.Enter != "" {
		enter = d.Enter
	}
	put(dim.Render(" ") + accent.Render("↵") + dim.Render(" "+enter))
	return lines[:min(len(lines), height)]
}
