package programs

import (
	"strings"
	"testing"
)

func TestMuseCodeResumesItsSessionWithItsOwnResumeAndRefusesABranch(t *testing.T) {
	k := ByID(IDMuse)
	if !k.Learns(ConversationOwnFolder) || k.Learns(ConversationNamed) || k.Learns(ConversationListed) {
		t.Errorf("how its session is learned: %v", k.conversations)
	}
	for _, a := range []Action{Pause, Restart, BringBack, Close} {
		if !k.Allows(a) {
			t.Errorf("action %d refused: %q", a, k.Rule(a).Reason)
		}
	}
	if k.Allows(Branch) || !strings.Contains(k.Rule(Branch).Reason, "/fork") {
		t.Errorf("branch: %+v", k.Rule(Branch))
	}
	l := k.Launch()
	if got := strings.Join(Filled(l.Resume, "01a286a5-e6bd-7522-90f9-08f98ffb5131", "/w"), " "); got != "resume 01a286a5-e6bd-7522-90f9-08f98ffb5131" {
		t.Errorf("resume words %q", got)
	}
	id := "01a286a5-e6bd-7522-90f9-08f98ffb5131"
	for _, c := range [][]string{
		{"muse", "resume", id},
		{"muse", "--model", "m", "resume", id},
		{"/opt/bin/muse", "resume", id, "--reasoning-effort", "high"},
	} {
		if k.OneShot(c) || !k.Resumes(c, id) {
			t.Errorf("%q: one-shot %v, resumes %v", c, k.OneShot(c), k.Resumes(c, id))
		}
	}
	for _, c := range [][]string{{"muse", "resume", "--last"}, {"muse", "resume"}} {
		if k.OneShot(c) {
			t.Errorf("%q is taken for a one-shot", c)
		}
	}
	if !k.OneShot([]string{"muse", "exec", "hi"}) || !k.OneShot([]string{"muse", "sessions", "--json"}) {
		t.Error("a one-shot muse command is listed as an agent")
	}
}
