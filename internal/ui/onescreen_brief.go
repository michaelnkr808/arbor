package ui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/programs"
)

// OneBrief is what the right pane shows while the cursor is on a project
// heading and nothing is shown beside Arbor, and what the :brief panel shows:
// the project's shared brief, who keeps it, and how old it is.
type OneBrief struct {
	Project string
	Lead    string // "" when the project has no lead yet
	Exists  bool   // false when there is no brief file yet
	Written bool   // false when the file is missing or still only the template's headings
	Text    string
	Age     string // "3h"; "" when the file does not exist
	Panel   bool   // the :brief panel, which also says how the brief is used
	// Group is one dim line under the lead line about the project's group: the
	// project it sits inside, or how many projects sit inside it. "" for none.
	Group string
}

// OneBriefTitle is the right pane box's title.
func OneBriefTitle(b OneBrief) string { return "brief · " + b.Project }

// briefRule is the one line that says when agents read the brief. It does not
// change: only a project with a lead tells its agents about the brief.
const briefRule = "Agents are told to read the brief only when the project has a lead."

// RenderOneBrief draws the brief into exactly height lines of width columns:
// the lead and age, then the file's text wrapped (headings in the accent), or
// the one line that says what to do when there is nothing to show yet.
func RenderOneBrief(b OneBrief, width, height int) []string {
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
	say, quiet := text.Render, dim.Render
	blank()
	switch {
	case !b.Panel && b.Lead == "" && !b.Exists:
		// A project with no lead is the common case, and the first screen of
		// a new install: the welcome's keys (how to start an agent) come
		// first, and the lead hint, which needs an agent, after them.
		lines = append(lines[:0], RenderOneWelcome(width, height, false)...)
		for len(lines) > 0 && strings.TrimSpace(ansi.Strip(lines[len(lines)-1])) == "" {
			lines = lines[:len(lines)-1]
		}
		blank()
		wrap(quiet, "No lead yet. Once agents run here, :lead on one makes it this project's lead. It keeps this brief. "+programs.With(programs.PlainStart)+" agents started in the project read it, and on another program the ones started with an identity. :brief opens the brief, and e writes it yourself.")
	default:
		head := "no lead"
		if b.Lead != "" {
			head = "lead · " + b.Lead
		}
		if b.Exists && b.Age != "" {
			head += " · " + b.Age
		} else if !b.Exists {
			head += " · no file yet"
		}
		put(quiet(" " + MiddleCut(head, room)))
		if b.Group != "" {
			put(quiet(" " + OneLine(b.Group)))
		}
		switch {
		case b.Panel && b.Lead == "":
			wrap(quiet, "There is no lead. :lead on an agent's row sets one. "+briefRule)
		case b.Panel:
			wrap(quiet, briefRule)
		case b.Lead == "":
			wrap(quiet, "No lead. :lead on an agent's row sets one.")
		}
		blank()
		switch {
		case !b.Exists:
			wrap(say, "There is no brief file yet. Press e to start one from the template.")
		case b.Lead != "" && !b.Written:
			wrap(say, b.Lead+" is the lead but hasn't written the brief yet. It will fill in the goal, what is decided, what is in flight and the open questions. Press e to write it yourself.")
		default:
			for _, raw := range strings.Split(strings.TrimRight(b.Text, "\n"), "\n") {
				raw = strings.TrimRight(raw, " \t")
				if raw == "" {
					blank()
					continue
				}
				style := say
				if strings.HasPrefix(raw, "#") {
					style, raw = accent.Render, strings.TrimSpace(strings.TrimLeft(raw, "#"))
				}
				wrap(style, raw)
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
