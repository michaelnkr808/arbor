package workspace

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestArborSendReachesEveryProgramWhoseRepliesAreTypedAndHeld(t *testing.T) {
	for _, k := range programs.All() {
		want := k.Allows(programs.Reply) && !k.IsAntigravity()
		if got := MailProgram(k.Program); got != want {
			t.Errorf("%s: arbor send reaches it %v, want %v", k.Name, got, want)
		}
	}
	for _, id := range []string{programs.IDGrok, programs.IDMuse} {
		if !MailProgram(programs.ByID(id).Program) {
			t.Errorf("%s is not reached", programs.ByID(id).Name)
		}
	}
	if MailProgram(programs.ByID(programs.IDAntigravity).Program) || MailProgram("nope") {
		t.Error("a program Arbor holds no message for is reached")
	}
}
