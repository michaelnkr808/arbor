package agentsview

import (
	"errors"
	"testing"
)

// AnswerSent is true only for the good end of an answer the owner gave by
// hand: a numbered answer, or a reply typed in the reply box.
func TestAnswerSentOnlyForTheOwnersOwnAnswers(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.seePrompt(permScreen)
	cmd, _ := r.choose("1")
	if cmd == nil {
		t.Fatalf("no answer sent: %q", r.h.notice)
	}
	msg := cmd()
	if name, ok := AnswerSent(msg); !ok || name != "ag" {
		t.Errorf("a numbered answer that went through: %q %v (%#v)", name, ok, msg)
	}
	r.s.Update(msg)

	r = newAnswerRig(t, idleClaudeScreen)
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("next one"))
	cmd, _ = r.key("r")
	r.run(t, cmd)
	r.typeText("next one")
	cmd, _ = r.key("enter")
	if cmd == nil {
		t.Fatalf("no reply sent: %q", r.h.notice)
	}
	msg = cmd()
	if name, ok := AnswerSent(msg); !ok || name != "ag" {
		t.Errorf("a reply from the box that went through: %q %v (%#v)", name, ok, msg)
	}

	for _, m := range []any{
		AnswerDoneMsg{Name: "ag", Err: errors.New("the screen changed")},
		ReplyDoneMsg{Name: "ag", Box: true, Err: errors.New("no such pane")},
		ReplyDoneMsg{Name: "ag"}, // sent for the owner: an agent fold's summary, a worker's reply in one go
		ReplyProbeMsg{},
	} {
		if _, ok := AnswerSent(m); ok {
			t.Errorf("%#v counts as an answer the owner sent", m)
		}
	}
}
