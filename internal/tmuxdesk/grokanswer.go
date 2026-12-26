package tmuxdesk

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	RefusalGrokCut  = "Arbor can't be sure it sees all of Grok Build's question; Enter shows its pane, answer it there"
	RefusalGrokKeys = "Keys in Grok Build's pane don't go to its choices now; Enter shows its pane, answer it there"

	grokAnswerTries   = 5
	grokNextOption    = "Tab:next option"
	grokExpandKey     = "Ctrl+f:expand"
	grokEditsRow      = "Yes, allow edits "
	grokEditsRowWhole = "session"
	grokYes           = "Yes"
	grokYesProceed    = "Yes, proceed"
	grokRuleAsks      = "A permission rule asks before this action."
	grokEdgeRoom      = 3
	grokNarrow        = "┃│›❯○●•←→·…"
)

var (
	grokSelectKey = regexp.MustCompile(`^[1-9]/([1-9]):select\b`)
	grokWhose     = regexp.MustCompile(`^(?:Subagent ".*" \(.*\)|Child session \(untracked\)):$`)
	grokAllowAsk  = regexp.MustCompile(`^Allow \S.*\?$`)
	grokEditAsk   = regexp.MustCompile(`^Allow Edit to \S.*\?$`)
	grokBrackets  = map[string]string{"{": "}", "[": "]"}
)

func (p Prompt) Program() programs.Kind { return p.Kind.program() }

func (p Prompt) Subject() int { return p.subject }

func ParsePromptFor(program, screen string) Prompt {
	if programs.ByProgram(program).AnswersCardOnly() {
		if p := parseGrokApproval(cleanLines(screen)); p.Kind != PromptNone {
			return p
		}
	}
	return ParsePrompt(screen)
}

func parseGrokApproval(lines []string) Prompt {
	a, ok := readGrokApproval(lines)
	if !ok {
		return Prompt{}
	}
	rows, focused, folded := grokCardKeys(lines[len(lines)-1])
	if !focused || anyStartsWith(a.labels, []string{grokTypedReject}) {
		return Prompt{Kind: PromptRefused, Refusal: RefusalGrokKeys}
	}
	rest, subject := a.says()
	if folded || a.cutShort(rows) || grokAtEdge(lines) || len(subject) == 0 {
		return Prompt{Kind: PromptRefused, Refusal: RefusalGrokCut}
	}
	p := Prompt{Kind: PromptGrokApproval, Options: a.options(), above: slices.Concat(rest, subject), subject: len(subject)}
	p.Block = strings.Join(slices.Concat(p.above, a.choices), "\n")
	return p
}

func grokCardKeys(footer string) (rows int, focused, folded bool) {
	next := false
	for _, part := range strings.Split(footer, grokBoxSide) {
		part = strings.TrimSpace(part)
		if m := grokSelectKey.FindStringSubmatch(part); m != nil {
			rows, _ = strconv.Atoi(m[1])
		}
		next = next || strings.HasPrefix(part, grokNextOption)
		folded = folded || strings.HasPrefix(part, grokExpandKey)
	}
	return rows, rows > 0 && next, folded
}

func grokAtEdge(lines []string) bool {
	footer := strings.TrimRight(lines[len(lines)-1], " ")
	margin := indentOf(footer)
	edge := max(utf8.RuneCountInString(footer), grokStatusEnd(lines, margin)) - grokEdgeRoom
	return slices.ContainsFunc(grokCardRows(lines), func(row string) bool {
		return margin+utf8.RuneCountInString(grokCardBar)+grokWidth(strings.TrimRight(row, " ")) >= edge
	})
}

func grokStatusEnd(lines []string, margin int) int {
	inCard := false
	for _, l := range slices.Backward(lines) {
		_, card := grokCardRow(l, margin)
		if inCard && !card {
			if l = strings.TrimRight(l, " "); strings.HasSuffix(l, grokStop) {
				return utf8.RuneCountInString(l)
			}
			return 0
		}
		inCard = inCard || card
	}
	return 0
}

func grokWidth(row string) int {
	width := 0
	for _, r := range row {
		width++
		if r >= 0x1100 && !strings.ContainsRune(grokNarrow, r) {
			width++
		}
	}
	return width
}

func (a grokApproval) options() []Option {
	var out []Option
	for _, choice := range a.choices {
		if m := optionLine.FindStringSubmatch(choice); m != nil {
			n, _ := strconv.Atoi(m[1])
			out = append(out, Option{Number: n, Label: m[2]})
		}
	}
	return out
}

func (a grokApproval) cutShort(rows int) bool {
	options := a.options()
	if !a.whole() || len(options) == 0 {
		return true
	}
	if len(a.labels) < rows && options[len(options)-1].Number < rows {
		return true
	}
	return slices.ContainsFunc(a.labels, func(l string) bool {
		return strings.HasPrefix(l, grokEditsRow) && !strings.HasSuffix(l, grokEditsRowWhole)
	})
}

func (a grokApproval) says() (rest, subject []string) {
	rows := slices.DeleteFunc(slices.Clone(a.head), func(l string) bool { return strings.TrimSpace(l) == "" })
	if n := len(rows); n > 0 && grokKeyRow.MatchString(strings.TrimSpace(rows[n-1])) {
		rows = rows[:n-1]
	}
	if len(rows) > 0 && grokWhose.MatchString(strings.TrimSpace(rows[0])) {
		rest, rows = []string{strings.TrimSpace(rows[0])}, rows[1:]
	}
	if len(rows) == 0 {
		return nil, nil
	}
	title, marked := strings.CutPrefix(strings.TrimSpace(rows[0]), grokFocusMark)
	title, body := strings.TrimSpace(title), rows[1:]
	edits := anyStartsWith(a.labels, []string{grokEditsRow})
	yes := slices.Contains(a.labels, grokYes)
	var after []string
	switch {
	case slices.Contains(a.labels, grokYesProceed) && !edits && !yes:
		subject, after = grokCommand(body, marked)
	case edits && yes && grokEditAsk.MatchString(title):
		return slices.Concat(rest, grokPlain(body)), []string{title}
	case !edits && yes && anyStartsWith(a.labels, []string{grokAlwaysAllow, grokNeverAllow}) && grokAllowAsk.MatchString(title):
		subject, after = grokTool(body)
	}
	return slices.Concat(rest, []string{title}, after), subject
}

func grokCommand(body []string, marked bool) (command, after []string) {
	n := slices.IndexFunc(body, func(l string) bool {
		_, barred := grokUnbarred(l)
		return marked && !barred || strings.TrimSpace(l) == grokRuleAsks
	})
	if n < 0 {
		n = len(body)
	}
	command, after = grokPlain(body[:n]), grokPlain(body[n:])
	if slices.ContainsFunc(body[n:], func(l string) bool { _, barred := grokUnbarred(l); return barred }) {
		return nil, after
	}
	if slices.ContainsFunc(command, func(l string) bool { return strings.Contains(strings.ReplaceAll(l, "<<<", ""), "<<") }) {
		return nil, after
	}
	return command, after
}

func grokTool(body []string) (tool, after []string) {
	first, last := -1, -1
	for i, l := range body {
		row, _ := grokUnbarred(l)
		text := strings.TrimSpace(row)
		switch {
		case first < 0 && grokBrackets[text] != "":
			first = i
		case first >= 0 && last < 0:
			open, _ := grokUnbarred(body[first])
			if text == grokBrackets[strings.TrimSpace(open)] && indentOf(row) == indentOf(open) {
				last = i
			}
		}
	}
	if first < 1 || last < 0 {
		return nil, grokPlain(body)
	}
	return grokPlain(body[:last+1]), grokPlain(body[last+1:])
}

func grokUnbarred(row string) (string, bool) {
	if inside, ok := strings.CutPrefix(strings.TrimSpace(row), grokBoxSide); ok {
		return strings.TrimRight(inside, " "), true
	}
	return row, false
}

func grokPlain(rows []string) []string {
	var out []string
	for _, l := range rows {
		row, _ := grokUnbarred(l)
		if row = strings.TrimSpace(row); row != "" {
			out = append(out, row)
		}
	}
	return out
}
