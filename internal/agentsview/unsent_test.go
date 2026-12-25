package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestEveryProgramsUnsentMessageIsOwedWhenArborQuits(t *testing.T) {
	for _, p := range programs.All() {
		r := newAnswerRig(t, idleClaudeScreen)
		a := &r.s.agents.Answer
		a.Kept = &keptReply{Who: answerTarget{Name: "ag", Program: p.Program}, Text: "kept"}
		a.Project.keptBy = map[string]*keptReply{"cy": {Who: answerTarget{Name: "cy", Program: p.Program}, Text: "of a project"}}
		a.Sending = &keptReply{Who: answerTarget{Name: "bo", Program: p.Program}, Text: "going"}
		got := r.s.UnsentTexts(false)
		if len(got) != 3 || got[0] != (UnsentText{To: "ag", Text: "kept"}) || got[1] != (UnsentText{To: "cy", Text: "of a project"}) || got[2] != (UnsentText{To: "bo", Text: "going", Going: true}) {
			t.Errorf("%s: %+v", p.Program, got)
		}
	}
}
