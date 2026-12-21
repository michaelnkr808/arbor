package agentsview

import (
	"strings"
	"testing"
)

func TestADigitPressedAgainAfterARefusalIsSent(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	r.setScreens(t, "_7", idleClaudeScreen)
	cmd, used := r.choose("3")
	if !used || cmd == nil {
		t.Fatalf("A 3 refused at once: notice %q", r.h.notice)
	}
	r.run(t, cmd)
	if !strings.Contains(r.h.notice, "screen changed") || len(r.typed()) != 0 {
		t.Fatalf("first press: notice %q, typed %q", r.h.notice, r.typed())
	}
	r.setScreens(t, "_7", permScreen)
	r.seePrompt(permScreen)
	cmd, used = r.choose("3")
	if !used || cmd == nil || strings.Contains(r.h.notice, "Just answered") {
		t.Fatalf("second press not sent: notice %q", r.h.notice)
	}
	r.run(t, cmd)
	if got := r.typed(); len(got) != 1 || !strings.HasSuffix(got[0], "-l -- 3") {
		t.Errorf("typed %q (notice %q)", got, r.h.notice)
	}
}
