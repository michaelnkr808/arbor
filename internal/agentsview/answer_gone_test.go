package agentsview

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

func TestARefusedReplyStaysInTheBoxWhenTheAgentsRowGoes(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("keep me")
	t.Setenv("FAKE_TMUX_GONE", "1")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if want := "That pane isn't running the agent any more; nothing was typed. Your message is back in the box"; r.h.notice != want {
		t.Errorf("notice %q\nwant %q", r.h.notice, want)
	}
	r.s.agents.Sessions = nil
	if row, ok := r.s.CursorRow(); ok && row.TmuxName == "ag" {
		t.Fatal("the row is still under the cursor")
	}
	r.key("x")
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Input.Value() != "keep mex" {
		t.Fatalf("open %v text %q: the message was lost with the row", r.s.ReplyOpen(), r.s.agents.Answer.Reply.Input.Value())
	}
	if lines := strings.Join(r.s.ReplyLines(), "\n"); !strings.Contains(lines, "Not sent to ag (Esc drops it):") || !strings.Contains(lines, "keep mex") {
		t.Errorf("box:\n%s", lines)
	}
	r.key("enter")
	if want := "ag's agent is gone, so nothing is sent from here; copy the message, or Esc drops it"; r.h.notice != want || !r.s.ReplyOpen() {
		t.Errorf("enter: notice %q open %v", r.h.notice, r.s.ReplyOpen())
	}
	if got := r.typed(); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
	r.key("esc")
	if r.s.ReplyOpen() || r.s.agents.Answer.Kept != nil {
		t.Errorf("esc: open %v kept %+v", r.s.ReplyOpen(), r.s.agents.Answer.Kept)
	}
}

func TestAGoneBoxSendsWhenTheAgentIsBack(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("again")
	t.Setenv("FAKE_TMUX_GONE", "1")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	t.Setenv("FAKE_TMUX_GONE", "")
	r.setScreens(t, "_7", idleClaudeScreen, typedClaude("again"))
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if got := r.typed(); len(got) != 2 || got[1] != "send-keys -t %7 Enter" || r.h.notice != "Replied to ag" || r.s.ReplyOpen() {
		t.Errorf("typed %q notice %q open %v", got, r.h.notice, r.s.ReplyOpen())
	}
}

func TestAReplyThatLandedOnTheShellSaysSo(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	var reads atomic.Int32
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		if reads.Add(1) > 1 {
			return map[int]int{100: 1}, nil
		}
		return map[int]int{4242: 100, 100: 1}, nil
	}
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("echo hi")
	r.setScreens(t, "_7", idleClaudeScreen, "Killed: 9  claude\nbash-3.2$ echo hi\n")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	want := "The message went onto the shell's prompt in ag's pane, not to the agent, which ended as it was pasted; clear that line in ag's pane before pressing Enter there. Your message stays in the box: copy it from there, or Esc drops it"
	if r.h.notice != want {
		t.Errorf("notice %q\nwant %q", r.h.notice, want)
	}
	if got := r.typed(); len(got) != 1 || !strings.HasPrefix(got[0], "set-buffer") {
		t.Errorf("typed %q: only the paste, no Enter", got)
	}
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Input.Value() != "echo hi" {
		t.Errorf("open %v text %q", r.s.ReplyOpen(), r.s.agents.Answer.Reply.Input.Value())
	}
}

func TestAReplyWhoseAgentEndedAsItWasPastedSaysTheShellMayHaveIt(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	var reads atomic.Int32
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		if reads.Add(1) > 1 {
			return map[int]int{100: 1}, nil
		}
		return map[int]int{4242: 100, 100: 1}, nil
	}
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("echo hi")
	r.setScreens(t, "_7", idleClaudeScreen, "Killed: 9  claude\n")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if !strings.HasPrefix(r.h.notice, "ag's agent ended as the message was pasted, so the shell in its pane may have it; look at ag's pane and clear its prompt line before pressing Enter there") || strings.Contains(r.h.notice, "input box") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestAReplyWhoseAgentCannotBeToldSaysSo(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	r.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) {
		if r.pastes() > 0 {
			return nil, errors.New("ps failed")
		}
		return map[int]int{4242: 100, 100: 1}, nil
	}
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("echo hi")
	r.setScreens(t, "_7", idleClaudeScreen, "something else\n")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	if !strings.HasPrefix(r.h.notice, "The message may be in ag's input box or on the shell's line in its pane (Arbor could not tell whether the agent still runs); look at ag's pane before pressing Enter there") {
		t.Errorf("notice %q", r.h.notice)
	}
	for _, c := range r.typed() {
		if strings.HasSuffix(c, " Enter") {
			t.Errorf("an Enter was pressed: %q", r.typed())
		}
	}
}

func TestTheBoxKeepsItsTextWhenTheAgentEndsBeforeEnter(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	cmd, _ := r.key("r")
	r.run(t, cmd)
	r.typeText("keep me")
	r.s.agents.Sessions = nil
	if cmd, _ := r.key("enter"); cmd != nil {
		r.run(t, cmd)
	}
	if !r.s.ReplyOpen() || r.s.agents.Answer.Reply.Input.Value() != "keep me" {
		t.Fatalf("open %v text %q notice %q: Enter dropped the message", r.s.ReplyOpen(), r.s.agents.Answer.Reply.Input.Value(), r.h.notice)
	}
	if want := "ag's agent is gone, so nothing is sent from here; copy the message, or Esc drops it"; r.h.notice != want {
		t.Errorf("notice %q\nwant %q", r.h.notice, want)
	}
	if got := r.typed(); len(got) != 0 {
		t.Errorf("typed %q", got)
	}
	r.key("esc")
	if r.s.ReplyOpen() {
		t.Error("Esc did not drop it")
	}
}
