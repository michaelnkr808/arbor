package tmuxdesk

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type Question struct {
	About   string
	Choices string
}

func (q Question) Read() bool { return q.About != "" }

func NewQuestion(about, choices []string) Question {
	return Question{About: joinFilled(about), Choices: joinFilled(choices)}
}

func joinFilled(lines []string) string {
	var out []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func (p Prompt) Question() Question {
	if !p.Answerable() || !p.wholeBlock() {
		return Question{}
	}
	var about []string
	for _, l := range p.Above() {
		about = append(about, strings.TrimPrefix(l, "│"))
	}
	return NewQuestion(about, numbered(p.shownOptions()))
}

func (p Prompt) wholeBlock() bool {
	first, _, _ := strings.Cut(p.Block, "\n")
	lists := 0
	for _, l := range strings.Split(p.Block, "\n") {
		if optionNumber(l) == 1 {
			lists++
		}
	}
	if lists > 1 {
		return false
	}
	switch p.Kind {
	case PromptClaudePermission:
		return plainRule(first)
	case PromptClaudeChoice:
		return p.Whole
	case PromptClaudeTrust:
		return strings.HasPrefix(first, "Accessing workspace") || strings.HasPrefix(first, trustAddHeader)
	case PromptClaudeStartup:
		return true
	case PromptNone, PromptCodexApproval, PromptRefused, PromptGrokApproval:
	}
	return false
}

func (p Prompt) shownOptions() []Option {
	if p.Kind != PromptClaudeChoice {
		return p.Options
	}
	var out []Option
	for _, l := range strings.Split(p.Block, "\n") {
		if n := optionNumber(l); n == len(out)+1 {
			label := p.Label(n)
			if label == "" {
				label = strings.TrimSpace(optionLine.FindStringSubmatch(l)[2])
			}
			out = append(out, Option{Number: n, Label: label})
		}
	}
	return out
}

func numbered(options []Option) []string {
	var out []string
	for _, o := range options {
		out = append(out, strconv.Itoa(o.Number)+". "+o.Label)
	}
	return out
}

func PromptQuestion(program, screen string) Question {
	p := ParsePrompt(screen)
	if p.Kind.program().ID != programs.ByProgram(program).ID {
		return Question{}
	}
	return p.Question()
}

const codexFooterRows = 3

func CodexQuestion(screen string) Question {
	lines := cleanLines(screen)
	footer := -1
	for i := len(lines) - 1; i >= max(0, len(lines)-codexFooterRows) && footer < 0; i-- {
		if strings.Contains(lines[i], codexFooter) {
			footer = i
		}
	}
	first := -1
	for i := footer - 1; i >= 0 && first < 0; i-- {
		if optionNumber(lines[i]) == 1 {
			first = i
		}
	}
	if first < 0 {
		return Question{}
	}
	asks, head := codexTitle(lines, first)
	if asks < 0 {
		return Question{}
	}
	var options []Option
	for _, l := range lines[first:footer] {
		if m := optionLine.FindStringSubmatch(l); m != nil && optionNumber(l) == len(options)+1 {
			options = append(options, Option{Number: len(options) + 1, Label: strings.TrimSpace(m[2])})
			continue
		}
		options[len(options)-1].Label += " " + strings.TrimSpace(l)
	}
	for i := range options {
		options[i].Label = hotkeyTail.ReplaceAllString(options[i].Label, "")
	}
	command := first
	for i := head; i < first; i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "$ ") {
			command = i
			break
		}
	}
	var words []string
	for _, l := range lines[asks:head] {
		words = append(words, strings.TrimSpace(l))
	}
	about := append([]string{strings.Join(words, " ")}, lines[command:first]...)
	return NewQuestion(append(about, lines[head:command]...), numbered(options))
}

const codexTitleRows = 3

func codexTitle(lines []string, first int) (asks, head int) {
	for asks = first - 1; asks >= 0; asks-- {
		t := strings.TrimSpace(lines[asks])
		if strings.HasPrefix(t, codexQuestion) || strings.HasPrefix(t, claudeQuestion) {
			break
		}
	}
	if asks < 0 {
		return -1, -1
	}
	head = asks + 1
	for !strings.HasSuffix(lines[head-1], "?") {
		if head == first || head-asks == codexTitleRows {
			return -1, -1
		}
		head++
	}
	if head == first || !codexHeader(strings.TrimSpace(lines[head])) {
		return -1, -1
	}
	indent := indentOf(lines[head])
	for _, l := range lines[head:first] {
		if indentOf(l) < indent || optionNumber(l) == 1 {
			return -1, -1
		}
	}
	return asks, head
}

func codexHeader(trimmed string) bool {
	for _, h := range codexHeaders {
		if strings.HasPrefix(trimmed, h) {
			return true
		}
	}
	return false
}

var grokChoice = regexp.MustCompile(`^(\S.*?)\s{3,}([a-z])$`)

func GrokAsked(screen string) Question {
	if GrokNotIdle(screen) != GrokAsksWhy {
		return Question{}
	}
	if a, ok := readGrokApproval(grokLines(screen)); ok {
		if !a.whole() {
			return Question{}
		}
		return NewQuestion(a.about, a.choices)
	}
	var about, choices []string
	for _, l := range cleanLines(screen) {
		t := strings.TrimSpace(l)
		m := grokChoice.FindStringSubmatch(t)
		switch {
		case t == grokTrustAsk:
			about, choices = []string{t}, nil
		case len(about) > 0 && m != nil:
			choices = append(choices, m[1]+" ("+m[2]+")")
		case len(about) > 0 && len(choices) == 0:
			about = append(about, t)
		}
	}
	if len(choices) < 2 {
		return Question{}
	}
	return NewQuestion(about, choices)
}

const museCursor = "⟩"

var museChoice = regexp.MustCompile(`^(\d+)[.)]?\s+(\S.*)$`)

func MuseAsked(screen string) Question {
	if MuseQuestion(screen) == "" {
		return Question{}
	}
	var about, choices []string
	for _, l := range museAskRegion(cleanLines(screen)) {
		t := strings.TrimSpace(l)
		m := museChoice.FindStringSubmatch(strings.TrimSpace(strings.TrimPrefix(t, museCursor)))
		switch {
		case t == museTrustAsk:
			about, choices = []string{t}, nil
		case len(about) == 0:
		case strings.HasPrefix(t, museChoiceHint):
			if len(choices) < 2 {
				return Question{}
			}
			return NewQuestion(about, choices)
		case m != nil && m[1] == strconv.Itoa(len(choices)+1):
			choices = append(choices, m[1]+". "+m[2])
		case len(choices) > 0:
			choices[len(choices)-1] += " " + t
		default:
			about = append(about, t)
		}
	}
	return Question{}
}
