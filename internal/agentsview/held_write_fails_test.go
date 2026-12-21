package agentsview

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestHeldSentWhenTheResultCannotBeWrittenClaimsNothingKept(t *testing.T) {
	r, now := heldRig(t)
	r.hold(t, "old text")
	cmd, _ := r.key("r")
	if cmd != nil {
		r.run(t, cmd)
	}
	box := r.s.agents.Answer.Reply
	r.s.closeReply()
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("old text"))
	onStamp(t, func() {
		e := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: box.HoldProject, Agent: "ag", Shown: "s1",
			Program: "claude", Pane: "%7", PID: 4242, Text: "new text", At: now.UTC()}
		if res := r.s.saveHeld(e, true, box.HoldID, box.Who)().(heldMsg); res.err != nil || res.gone {
			t.Errorf("the change: %+v", res)
		}
	})
	home := r.h.ws.Home()
	r.s.agents.Ctx = tmuxdesk.WithAfterPaste(context.Background(), func() {
		if err := os.Chmod(home, 0o500); err != nil {
			t.Fatal(err)
		}
	})
	t.Cleanup(func() { os.Chmod(home, 0o700) })
	out := r.tick(t)
	onStamp(t, func() {})
	os.Chmod(home, 0o700)
	last := out[len(out)-1]
	if !last.sent || last.err == nil || last.keptDraft {
		t.Errorf("result %+v", last)
	}
	if strings.Contains(r.h.notice, "is kept") || !strings.Contains(r.h.notice, "could not write that down") || !strings.Contains(r.h.notice, "may still be held and sent too") {
		t.Errorf("notice %q", r.h.notice)
	}
}
