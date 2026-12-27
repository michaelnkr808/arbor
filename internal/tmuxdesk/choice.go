package tmuxdesk

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// This file reads Claude Code's generic numbered select dialog
// (PromptClaudeChoice).
//
// The idea in plain words: besides its permission prompt, Claude Code asks
// some questions in a plain list of numbered choices, such as "Turn on the
// plugin ...? 1. Not now 2. Turn it on" after a plugin was installed, or the
// model's own multiple-choice question. Those dialogs end with one fixed
// footer, "Enter to select · ↑/↓ to navigate · Esc to cancel", right at the
// bottom of the screen (in a named session, as every agent Arbor starts is,
// one rule line with the session's name sits under it). Arbor reads such a dialog only in that exact shape:
// the footer is the last line, right above it are options numbered 1, 2, 3
// in order (a rule line may sit between two of them, and an option may have
// deeper-indented lines under it), exactly one option carries the "❯"
// cursor. A numbered list anywhere else (in an agent's message, or one whose
// first options scrolled off) is never a prompt.

const (
	// choiceSelect and choiceNavigate are the footer's own words; a variant
	// adds more between them ("ctrl+g to edit in Vim").
	choiceSelect   = "Enter to select"
	choiceNavigate = "to navigate"
	// choiceWindow is how many lines above the footer the options are
	// looked for in, and how far above option 1 the dialog's top rule is.
	choiceWindow = 40
	// choiceFreeText starts the label of an option that opens a text field
	// instead of choosing ("Type something." / "Type something").
	choiceFreeText = "Type something"
)

// choiceHeader reports whether a line is the dialog's own first line, its
// tab line under the top rule (" ☐ Plugins", "←  ☐ Color  ☐ Fruit  ✔ Submit  →").
func choiceHeader(line string) bool {
	t := strings.TrimSpace(line)
	for _, mark := range []string{"☐", "☒", "←", "✔"} {
		if strings.HasPrefix(t, mark) {
			return true
		}
	}
	return false
}

// choiceFooter reports whether a line is the select dialog's footer.
func choiceFooter(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, choiceSelect) && strings.Contains(t, choiceNavigate) && strings.Contains(t, claudeFooter)
}

// sessionRule reports whether a line is the rule Claude Code draws under the
// dialog in a session started with --name (every agent Arbor starts): only
// ─ from the first column, or ─ then a short label and " ─" at its right end
// ("──────── cse101 ─"). A rule with other words in it, or with ─ inside the
// label, is not.
func sessionRule(line string) bool {
	if plainRule(line) {
		return true
	}
	body, ok := strings.CutSuffix(line, " ─")
	if !ok {
		return false
	}
	i := strings.IndexFunc(body, func(r rune) bool { return r != '─' })
	if i < 8*len("─") || body[i] != ' ' {
		return false
	}
	label := strings.TrimSpace(body[i:])
	n := utf8.RuneCountInString(label)
	return n > 0 && n <= 48 && !strings.Contains(label, "─") && label == body[i+1:]
}

// checkBox reports whether an option's label starts with a multi-select box
// ("[ ] Red", "[✔] Blue").
func checkBox(label string) bool {
	r := []rune(label)
	return len(r) >= 3 && r[0] == '[' && (r[2] == ']' || len(r) >= 4 && r[3] == ']')
}

// choiceOption is one option line of the dialog as parseChoice found it.
type choiceOption struct {
	at     int // its line
	num    int
	label  string
	cursor bool
}

// optionColumn is the column (in runes) of an option line's number.
func optionColumn(line string) int {
	for i, r := range line {
		if r >= '0' && r <= '9' {
			return utf8.RuneCountInString(line[:i])
		}
	}
	return 0
}

// parseChoice reads the select dialog at the bottom of the screen (lines are
// cleaned, with the trailing rules dropped). Anything else is the zero
// Prompt.
func parseChoice(lines []string) Prompt {
	footer := len(lines) - 1
	if footer >= 0 && sessionRule(lines[footer]) {
		footer-- // a named session's rule under the dialog ("──── cse101 ─"); one, and nothing else
	}
	if footer < 2 || !choiceFooter(lines[footer]) {
		return Prompt{}
	}
	var opts []choiceOption // bottom up
	var below []string      // lines under the option being looked for, bottom up
	rule := false
	found1 := false
	for i := footer - 1; i >= max(0, footer-choiceWindow); i-- {
		line := lines[i]
		if m := optionLine.FindStringSubmatch(line); m != nil {
			n, err := strconv.Atoi(m[1])
			if err != nil {
				return Prompt{}
			}
			col := optionColumn(line)
			label := strings.TrimSpace(m[2])
			for j := len(below) - 1; j >= 0; j-- { // its own lines, deeper in: a description, kept out of the label (it stays in Block)
				if indentOf(below[j]) <= col {
					return Prompt{}
				}
			}
			below = nil
			opts = append(opts, choiceOption{at: i, num: n, label: strings.Join(strings.Fields(label), " "), cursor: strings.HasPrefix(strings.TrimSpace(line), "❯")})
			if n == 1 {
				found1 = true
				break
			}
			continue
		}
		if plainRule(line) {
			if rule || len(opts) == 0 || len(below) > 0 {
				return Prompt{} // one rule, between two options
			}
			rule = true
			continue
		}
		below = append(below, line)
	}
	if !found1 || len(opts) < 2 || len(opts) > 9 {
		return Prompt{}
	}
	cursors := 0
	var options []Option
	for j := len(opts) - 1; j >= 0; j-- { // top down
		o := opts[j]
		if o.num != len(opts)-j {
			return Prompt{} // 1, 2, 3 in order
		}
		if checkBox(o.label) {
			return Prompt{} // a multi-select dialog: a digit only ticks a box
		}
		free := strings.HasPrefix(o.label, choiceFreeText)
		if o.cursor {
			cursors++
			if free {
				return Prompt{} // its text field has the keys: a digit would be typed into it
			}
		}
		if !free {
			options = append(options, Option{Number: o.num, Label: o.label})
		}
	}
	if cursors != 1 || len(options) == 0 {
		return Prompt{}
	}
	first := opts[len(opts)-1].at
	start, whole := max(0, first-blockContext), false
	for i := first - 1; i >= max(0, first-choiceWindow); i-- {
		if plainRule(lines[i]) { // the dialog's top rule: the transcript above it is not part of it
			start, whole = i, i+1 < first && choiceTop(lines, i)
			break
		}
	}
	for i := range start {
		whole = whole && !choiceTop(lines, i)
	}
	return Prompt{Kind: PromptClaudeChoice, Options: options, Block: blockText(lines[start : footer+1]), Whole: whole}
}
