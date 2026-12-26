package tmuxdesk

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/michaelnkr808/arbor/internal/programs"
)

const (
	RefusalGrokCut  = "Grok Build cut its question short on this screen; Enter shows its pane, answer it there"
	RefusalGrokKeys = "Keys in Grok Build's pane don't go to its choices now; Enter shows its pane, answer it there"

	grokAnswerTries   = 5
	grokNextOption    = "Tab:next option"
	grokExpandKey     = "Ctrl+f:expand"
	grokEditAsk       = "Allow Edit to "
	grokEditsRow      = "Yes, allow edits "
	grokEditsRowWhole = "session"
)

var grokSelectKey = regexp.MustCompile(`^[1-9]/([1-9]):select\b`)

func (p Prompt) Program() programs.Kind { return p.Kind.program() }

func parseGrokApproval(lines []string) Prompt {
	a, ok := readGrokApproval(lines)
	if !ok {
		return Prompt{}
	}
	rows, focused, folded := grokCardKeys(lines[len(lines)-1])
	switch {
	case !focused || anyStartsWith(a.labels, []string{grokTypedReject}):
		return Prompt{Kind: PromptRefused, Refusal: RefusalGrokKeys}
	case folded || a.cutShort(rows):
		return Prompt{Kind: PromptRefused, Refusal: RefusalGrokCut}
	}
	p := Prompt{Kind: PromptGrokApproval, Options: a.options(), above: filled(a.about)}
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
	if !a.whole() || len(filled(a.about)) == 0 || len(options) == 0 {
		return true
	}
	if len(a.labels) < rows && options[len(options)-1].Number < rows {
		return true
	}
	if anyStartsWith(a.about, []string{grokEditAsk}) && !slices.ContainsFunc(a.about, func(l string) bool { return strings.HasSuffix(l, "?") }) {
		return true
	}
	return slices.ContainsFunc(a.labels, func(l string) bool {
		return strings.HasPrefix(l, grokEditsRow) && !strings.HasSuffix(l, grokEditsRowWhole)
	})
}

func filled(lines []string) []string {
	return slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.TrimSpace(l) == "" })
}
