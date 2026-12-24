package ui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// OneTeam is what the :team panel shows: a project's team file (who works in
// the project and what each agent is for), how old it is, and whether the
// owner wrote any of its lines.
type OneTeam struct {
	Project string
	Text    string // the file's text, "" when there is none
	Age     string // "3m"; "" when there is no file
	Exists  bool
	Off     bool // the Team file setting is off
	Owned   int  // lines the owner wrote
}

// OneTeamTitle is the panel's title.
func OneTeamTitle(t OneTeam) string { return "team · " + t.Project }

// teamRule is the one dim paragraph that says how the file is used. It does
// not change.
var teamRule = programs.With(programs.PlainStart) + " agents Arbor starts in this project are told where this file is, and to ask the agent whose area a piece of work is in instead of doing it itself; on another program, only the ones started with an identity. " +
	"Each line comes from the summary model, once per agent. e changes a line (yours then stays); :team refresh asks the model again."

// RenderOneTeam draws the team panel into exactly height lines of width
// columns: the age and the owner's share, the rule, then the file's agent
// lines (the name in the accent), or the one line that says why there is
// nothing to show.
func RenderOneTeam(t OneTeam, width, height int) []string {
	var lines []string
	text, dim, accent := ThemeOn(ThemeText), ThemeOn(ThemeDim), ThemeOn(ThemeAccent)
	room := max(1, width-2)
	blank := func() { lines = append(lines, ThemePad("", width, "")) }
	put := func(s string) { lines = append(lines, ThemePad(ansi.Truncate(s, width, "…"), width, "")) }
	wrap := func(style func(...string) string, s string) {
		for _, l := range WrapText(s, room) {
			put(style(" " + l))
		}
	}
	blank()
	head := "Arbor keeps this file"
	switch {
	case t.Off:
		head = "off"
	case t.Exists && t.Age != "":
		head += " · " + t.Age
	case !t.Exists:
		head += " · no file yet"
	}
	if t.Owned > 0 {
		head += " · " + plural(t.Owned, "line") + " yours"
	}
	put(dim.Render(" " + MiddleCut(head, room)))
	wrap(dim.Render, teamRule)
	blank()
	switch {
	case t.Off:
		wrap(text.Render, "The team file is off, so agents are not told about each other. Settings, Team file, turns it on.")
	case !t.Exists:
		wrap(text.Render, "There is no team file yet. Arbor writes it once it has listed this project's agents.")
	default:
		for _, raw := range strings.Split(strings.TrimRight(t.Text, "\n"), "\n") {
			raw = OneLine(raw)
			switch {
			case raw == "":
				blank()
			case strings.HasPrefix(raw, "#"):
				wrap(accent.Render, strings.TrimSpace(strings.TrimLeft(raw, "#")))
			case strings.HasPrefix(raw, "- "):
				name, rest, ok := strings.Cut(strings.TrimPrefix(raw, "- "), ": ")
				if !ok {
					wrap(text.Render, raw)
					continue
				}
				first := true
				for _, l := range WrapText(name+": "+rest, max(1, room-2)) {
					if first {
						if after, ok := strings.CutPrefix(l, name+":"); ok {
							put(text.Render(" • ") + accent.Render(name+":") + text.Render(after))
						} else {
							put(text.Render(" • ") + accent.Render(l))
						}
						first = false
						continue
					}
					put(text.Render("   " + l))
				}
			default:
				wrap(dim.Render, raw)
			}
		}
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	for len(lines) < height {
		blank()
	}
	return lines
}

// plural is "1 line", "2 lines".
func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}
