package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// This file is the node view's bottom line: the question that takes it over,
// the count of who needs you, and the keys it names when there is no project
// to take them from.

// needYou words the number of workers waiting for approval: "1 needs you",
// "2 need you".
func needYou(n int) string {
	if n == 1 {
		return "1 needs you"
	}
	return fmt.Sprintf("%d need you", n)
}

// SplitPrompt cuts a question that is too wide for one status line into the
// line the bar shows and the rest, which goes on the line under it. The question is wrapped at spaces, so the verb at the
// start and the y/n after it stay on the first line and the details follow. A
// prompt that fits, or one with escape codes (a text box with its cursor), is
// returned as it is with nothing left over.
func SplitPrompt(prompt string, width int) (first, rest string) {
	if width < 3 || strings.Contains(prompt, "\x1b") || ansi.StringWidth(" "+OneLine(prompt)) <= width {
		return prompt, ""
	}
	lines := WrapText(OneLine(prompt), width-2)
	return lines[0], strings.Join(lines[1:], " ")
}

// NamePrompt is the question for an agent's session name, drawn as a centred
// box in the same look as the picker it follows.
type NamePrompt struct {
	Where   string // "Start in: Notes  ~/Notes"
	Input   string // the text box with its label and cursor
	Hints   []Hint
	Warning string // a start's warning that has to be read before Enter works
	Notice  string // why the last answer was refused
}

const namePromptTitle = "Name the agent"

func namePromptContentW(width int) int { return max(1, min(maxPickerWidth, width-6)) }

// NamePromptFieldWidth is how many columns of the typed name show in the box
// when the label is label.
func NamePromptFieldWidth(width int, label string) int {
	return max(1, namePromptContentW(width)-ansi.StringWidth(label)-1)
}

func namePromptLines(p NamePrompt, width, height int) (lines []string, innerW int, fits bool) {
	contentW := namePromptContentW(width)
	innerW = popupInner(contentW)
	wrapW := max(1, contentW)
	var tail []string
	for _, block := range []struct {
		text string
		fg   lipgloss.Color
	}{{p.Notice, ThemeNeeds}, {p.Warning, ThemeNeeds}} {
		if block.text == "" {
			continue
		}
		for _, l := range WrapText(OneLine(block.text), wrapW) {
			tail = append(tail, popLine(ThemeOn(block.fg).Render(l), innerW))
		}
	}
	hint := ThemeHint(innerW, p.Hints)
	build := func(where, gaps bool) []string {
		var out []string
		if where {
			out = append(out, popLine(ThemeOn(ThemeDim).Render(OneLine(p.Where)), innerW), popLine("", innerW))
		}
		out = append(out, popLine(p.Input, innerW))
		if len(tail) > 0 {
			if gaps {
				out = append(out, popLine("", innerW))
			}
			out = append(out, tail...)
		}
		if gaps {
			out = append(out, popLine("", innerW))
		}
		return append(out, hint)
	}
	for _, try := range [][2]bool{{true, true}, {false, true}, {false, false}} {
		if lines = build(try[0], try[1]); len(lines)+2 <= height {
			return lines, innerW, true
		}
	}
	if len(lines)+2 > height {
		lines = []string{popLine(p.Input, innerW)}
	}
	return lines, innerW, false
}

// NamePromptFits reports whether the box draws the whole warning and notice
// in a width x height window.
func NamePromptFits(p NamePrompt, width, height int) bool {
	_, _, fits := namePromptLines(p, width, height)
	return fits
}

// RenderNamePrompt draws the name question centred in a width x height window.
func RenderNamePrompt(p NamePrompt, width, height int) string {
	lines, innerW, _ := namePromptLines(p, width, height)
	if height < len(lines)+2 {
		blank := ThemePad("", width, "")
		rows := make([]string, max(1, height))
		for i := range rows {
			rows[i] = blank
		}
		rows[len(rows)-1] = ThemePad(ansi.Truncate(" "+p.Input, width, ""), width, "")
		return strings.Join(rows, "\n")
	}
	return popupPlace(namePromptTitle, lines, innerW, width, height)
}
