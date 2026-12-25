package programs

import (
	"strings"
	"testing"
)

func TestOnlyAntigravityStillCantTellItsConversationInASharedFolder(t *testing.T) {
	for _, k := range All() {
		why := k.SharedFolderReason()
		if want := k.IsAntigravity(); strings.Contains(why, "when the folder is shared") != want && !k.Learns(ConversationReported) {
			t.Errorf("%s: %q", k.Name, why)
		}
	}
	if k := ByID(IDMuse); !k.Learns(ConversationHeld) || k.SharedFolderReason() != "" {
		t.Errorf("Muse Code: %q", k.SharedFolderReason())
	}
	for _, a := range []Action{Pause, Close, Restart, BringBack} {
		if r := ByID(IDMuse).Rule(a); !r.Allowed || !strings.Contains(r.Note, "in a worktree of its own or in the project folder") {
			t.Errorf("rule %v: %+v", a, r)
		}
	}
}
