package tmuxdesk

import (
	"regexp"
	"slices"
	"strings"
)

const (
	RefusalUnread = "Arbor can't read all of that question; Enter shows its pane, answer it there"

	codexEditQuestion = "Would you like to make the following edits?"
)

var codexShortened = regexp.MustCompile(`^\s*\[… \d+ lines\]`)

func (p Prompt) WholeAbove() (lines []string, whole bool) {
	lines = p.Above()
	if p.Kind == PromptClaudeChoice {
		lines = append(lines, p.optionNotes()...)
	}
	return lines, p.allRead()
}

func (p Prompt) optionNotes() []string {
	lines := strings.Split(p.Block, "\n")
	var out []string
	notes := false
	for _, l := range lines[max(0, lastFirstOption(lines)) : len(lines)-1] {
		if l != "" && !boxRule(l) {
			out = append(out, l)
			notes = notes || optionNumber(l) == 0 && !choiceFooter(l)
		}
	}
	if !notes {
		return nil
	}
	return out
}

func WholeQuestion(block string, above []string) (lines []string, whole bool) {
	p := PromptOfBlock(block)
	if p.Kind == PromptNone {
		return above, true
	}
	lines, whole = p.WholeAbove()
	if p.Kind == PromptCodexApproval {
		whole = whole && slices.ContainsFunc(above, func(l string) bool { return strings.HasPrefix(l, codexQuestion) })
	}
	return lines, whole
}

func (p Prompt) allRead() bool {
	first, _, _ := strings.Cut(p.Block, "\n")
	switch p.Kind {
	case PromptClaudePermission:
		return plainRule(first)
	case PromptClaudeChoice, PromptCodexApproval:
		return p.Whole
	case PromptClaudeTrust:
		return strings.HasPrefix(first, "Accessing workspace") || strings.HasPrefix(first, trustAddHeader)
	case PromptClaudeStartup, PromptGrokApproval:
		return true
	case PromptNone, PromptRefused:
	}
	return false
}

func PromptOfBlock(block string) Prompt {
	lines := strings.Split(block, "\n")
	p := Prompt{Kind: footerKind(lines[len(lines)-1]), Block: block}
	switch p.Kind {
	case PromptNone:
		if slices.ContainsFunc(lines, func(l string) bool { return trustOption(l) != 0 }) {
			p.Kind = PromptClaudeTrust
		}
	case PromptClaudeChoice:
		p.Whole = choiceTop(lines, 0)
	case PromptCodexApproval:
		titles, _ := codexTitles(lines, lastFirstOption(lines), 0)
		if len(titles) > 0 {
			p.Whole = titles[len(titles)-1] < blockContext && codexWhole(lines[titles[0]:])
			p.Block = strings.Join(lines[titles[0]:], "\n")
		}
	case PromptClaudePermission, PromptClaudeStartup, PromptClaudeTrust, PromptGrokApproval, PromptRefused:
	}
	return p
}

func footerKind(last string) PromptKind {
	switch {
	case strings.Contains(last, claudeFooter) && strings.Contains(last, claudeAmend):
		return PromptClaudePermission
	case strings.Contains(last, codexFooter):
		return PromptCodexApproval
	case choiceFooter(last):
		return PromptClaudeChoice
	case strings.Contains(last, startupFooter) && strings.Contains(last, startupSkip):
		return PromptClaudeStartup
	}
	return PromptNone
}

func choiceTop(lines []string, rule int) bool {
	return rule+1 < len(lines) && plainRule(lines[rule]) && choiceHeader(lines[rule+1])
}

func lastFirstOption(lines []string) int {
	for i := len(lines) - 1; i >= 0; i-- {
		if optionNumber(lines[i]) == 1 {
			return i
		}
	}
	return -1
}

func parseCodexApproval(lines []string) Prompt {
	footer := len(lines) - 1
	first := lastFirstOption(lines[:footer])
	if first < 0 {
		return Prompt{}
	}
	options := yesToNo(lines[first:footer])
	if options == nil {
		return Prompt{}
	}
	titles, topSeen := codexTitles(lines, first, optionColumn(lines[first]))
	placed := len(titles) > 0
	if !placed {
		titles = nearestTitle(lines, first)
	}
	if !slices.ContainsFunc(titles, func(q int) bool { return codexFirstOption(lines, q, footer) == first }) {
		return Prompt{Refusal: RefusalUnread}
	}
	start, whole := titles[0], topSeen && codexWhole(lines[titles[0]:])
	if !placed || codexEdits(lines[start:]) {
		start = max(0, start-blockContext)
	}
	return Prompt{Kind: PromptCodexApproval, Options: options, Block: blockText(lines[start:]), Whole: whole}
}

func codexTitles(lines []string, first, column int) (titles []int, topSeen bool) {
	i := first - 1
	for ; i >= 0 && indentOf(lines[i]) >= column; i-- {
		if indentOf(lines[i]) == column && strings.HasPrefix(strings.TrimSpace(lines[i]), codexQuestion) {
			titles = append(titles, i)
		}
	}
	slices.Reverse(titles)
	return titles, len(titles) > 0 && (i >= 0 || titles[0] == 0)
}

func nearestTitle(lines []string, first int) []int {
	for i := first - 1; i >= max(0, first-blockContext); i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), codexQuestion) {
			return []int{i}
		}
	}
	return nil
}

func codexEdits(card []string) bool {
	return slices.ContainsFunc(card, func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), codexEditQuestion) })
}

func codexWhole(card []string) bool {
	return !codexEdits(card) && !slices.ContainsFunc(card, codexShortened.MatchString)
}
