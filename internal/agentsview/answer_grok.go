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

func (m *State) AnswersWithDigit(row Row) bool {
	k := rowKind(row)
	if !k.Has(programs.NumberedAnswers) {
		return false
	}
	return !k.AnswersCardOnly() || row.Asks != tmuxdesk.GrokQuestion && m.questionOf(row).Read()
}
