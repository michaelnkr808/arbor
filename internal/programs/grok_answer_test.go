package programs

import (
	"strings"
	"testing"
)

func TestWhichProgramsTakeANumberedAnswer(t *testing.T) {
	for id, want := range map[string]struct{ numbered, cardOnly bool }{
		IDClaudeCode:  {true, false},
		IDCodex:       {true, false},
		IDOpenCode:    {false, false},
		IDGrok:        {true, true},
		IDAntigravity: {false, false},
		IDMuse:        {false, false},
	} {
		k := ByID(id)
		if k.Has(NumberedAnswers) != want.numbered || k.AnswersCardOnly() != want.cardOnly {
			t.Errorf("%s: numbered %v, only its card %v", k.Name, k.Has(NumberedAnswers), k.AnswersCardOnly())
		}
		if says := strings.Contains(k.SupportNote(), "A and a number"); says != want.cardOnly {
			t.Errorf("%s: %q", k.Name, k.SupportNote())
		}
	}
	grok := ByID(IDGrok)
	if grok.Has(AnswerAll) || grok.Has(TrustQuestion) {
		t.Error("Grok Build's trust question or every agent's answer is taken")
	}
}
