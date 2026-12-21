package agentsview

import (
	"strings"
	"testing"
)

// Regression: claude started by hand in another window of
// the tmux session Arbor runs in was listed, but A and r refused it with
// "That's the session Arbor runs in". Arbor is its own pane, not its whole
// session: such an agent is answered and replied to like any other, and only
// Arbor's own pane is refused.

// inArborsSession makes the rig's Desk run inside tmux, in pane ownPane of
// the session "ag", which is also the session of the agent's pane %7.
func (r *answerRig) inArborsSession(t *testing.T, ownPane string) {
	t.Helper()
	t.Setenv("FAKE_TMUX_OWN", "ag")
	r.s.agents.OwnSession = "ag"
	r.s.desk.Getenv = func(k string) string {
		switch k {
		case "TMUX":
			return "/tmp/tmux-1/default,1,0"
		case "TMUX_PANE":
			return ownPane
		}
		return ""
	}
}

func TestAnAgentInAnotherWindowOfArborsSessionIsAnswered(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.inArborsSession(t, "%1") // Arbor is %1; the agent is %7 in the same session
	r.seePrompt(permScreen)
	cmd, used := r.choose("3")
	if !used || cmd == nil {
		t.Fatalf("A 3 refused: notice %q", r.h.notice)
	}
	r.run(t, cmd)
	if got := r.typed(); len(got) != 1 || got[0] != "send-keys -t %7 -l -- 3" {
		t.Errorf("typed %q (notice %q)", got, r.h.notice)
	}
}

func TestAnAgentInAnotherWindowOfArborsSessionGetsAReply(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.inArborsSession(t, "%1")
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("hello"))
	cmd, _ := r.key("r")
	r.run(t, cmd)
	if !r.s.ReplyOpen() {
		t.Fatalf("the box did not open; notice %q", r.h.notice)
	}
	r.typeText("hello")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], " -- hello ; if-shell ") || !strings.Contains(got[0], "paste-buffer -p -d -b ") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q (notice %q)", got, r.h.notice)
	}
}

// Arbor's pane is read again at each check: nothing is kept from the last one.
func TestTheOwnPaneIsReadAgainAtEachCheck(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	row, _ := r.s.CursorRow()
	for i, c := range []struct {
		ownPane string
		ok      bool
	}{{"%1", true}, {"%7", false}, {"%1", true}, {"", false}, {"%2", true}} {
		r.inArborsSession(t, c.ownPane)
		if _, why := r.s.answerTargetFor(row); (why == "") != c.ok {
			t.Errorf("step %d, Arbor in %q: why = %q, want ok %v", i, c.ownPane, why, c.ok)
		}
	}
}

func TestArborsOwnPaneIsStillRefused(t *testing.T) {
	r := newAnswerRig(t, permScreen)
	r.inArborsSession(t, "%7") // the listed agent's pane is Arbor's own
	row, _ := r.s.CursorRow()
	if _, why := r.s.answerTargetFor(row); !strings.Contains(why, "Arbor's own pane") {
		t.Errorf("why = %q, want Arbor's own pane refused", why)
	}
	r.seePrompt(permScreen)
	if cmd, _ := r.choose("1"); cmd != nil {
		t.Error("a digit answered Arbor's own pane")
	}
	if len(r.typed()) != 0 {
		t.Errorf("typed %q", r.typed())
	}
	// When tmux does not say which pane Arbor is, its whole session is
	// refused, as before: any pane of it could be Arbor.
	r.inArborsSession(t, "")
	if _, why := r.s.answerTargetFor(row); !strings.Contains(why, "session Arbor runs in") {
		t.Errorf("with Arbor's pane unknown, a pane of its session: why = %q", why)
	}
}
