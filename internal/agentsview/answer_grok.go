package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func promptOfProgram(p tmuxdesk.Prompt, k programs.Kind) bool {
	own := p.Program()
	return !p.Answerable() || own.ID == k.ID || !own.AnswersCardOnly() && !k.AnswersCardOnly()
}

func refusalFor(k programs.Kind, p tmuxdesk.Prompt) string {
	switch {
	case p.Kind != tmuxdesk.PromptRefused:
		return ""
	case !k.AnswersCardOnly(), p.Refusal == tmuxdesk.RefusalGrokCut, p.Refusal == tmuxdesk.RefusalGrokKeys:
		return p.Refusal
	case p.Refusal == tmuxdesk.RefusalTrust:
		return k.Lacks(programs.TrustQuestion)
	}
	return ""
}

func NoDigits(k programs.Kind) string {
	if ok, why := k.May(programs.Reply); !ok {
		return why
	}
	if !k.Has(programs.NumberedAnswers) {
		return k.Lacks(programs.NumberedAnswers)
	}
	return ""
}

func TakesDigit(k programs.Kind, p tmuxdesk.Prompt) bool {
	return p.Answerable() && promptOfProgram(p, k)
}

func CardRefusal(k programs.Kind, p tmuxdesk.Prompt) string {
	switch {
	case k.AnswersCardOnly():
		return refusalFor(k, p)
	case p.Refusal == tmuxdesk.RefusalUnread:
		return p.Refusal
	}
	return ""
}

func FitQuestion(above, options []string, width, height int) ([]string, bool) {
	return fitPrompt(above, append([]string{"", "Options"}, options...), max(1, len(above)), max(1, width), max(1, height))
}

const tooShortForSubject = "No room to show what the agent wants to do: make this pane taller, or press Enter and answer in its pane"

func promptLimit(p tmuxdesk.Prompt) int {
	if p.Subject() > 0 {
		return len(p.Above())
	}
	return maxPromptLines
}

func (m *State) AnswersWithDigit(row Row) bool {
	k := rowKind(row)
	if !k.Has(programs.NumberedAnswers) {
		return false
	}
	return !k.AnswersCardOnly() || row.Asks != tmuxdesk.GrokQuestion && m.questionOf(row).Read()
}
