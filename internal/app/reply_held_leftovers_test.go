package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func askingInbox(t *testing.T) (*previewEnv, func(time.Duration)) {
	e := newInboxPreviewEnv(t, treePermScreen)
	e.m.letterHold = true
	move := keyClock(e.m)
	goView(e.m, common.ViewAgents)
	e.key("tab")
	feed(e.m, e.m.agentsAfterKey())
	e.key("r")
	if !e.m.replyHeld.on {
		t.Fatalf("r on an agent that asks started no state: %q", e.m.notice)
	}
	return e, move
}

func TestTheHeldLineInTheInboxDoesNotSendYouToNumbersItIgnores(t *testing.T) {
	e, move := askingInbox(t)
	for i, when := range []string{"before a key", "after a key"} {
		if i == 1 {
			move(100 * time.Millisecond)
			e.key("1")
		}
		if !strings.Contains(e.m.notice, "asking a question") || strings.Contains(e.m.notice, "press a number") || strings.Contains(e.m.notice, "show it with Enter") {
			t.Errorf("%s the line is %q", when, e.m.notice)
		}
	}
}

func TestTheClosingLineNamesTheQuestionAsTheReason(t *testing.T) {
	e, move := askingInbox(t)
	move(100 * time.Millisecond)
	e.key("1")
	move(100 * time.Millisecond)
	e.key("esc")
	want := "It's asking a question with numbered options, so r opened no box; 1 key typed after it was dropped"
	if e.m.replyHeld.on || e.m.notice != want {
		t.Errorf("after Esc: state %v, line %q, want %q", e.m.replyHeld.on, e.m.notice, want)
	}
}

func TestTheHeldLineForAWorkingAgentDoesNotSendYouToWaitOrEnter(t *testing.T) {
	e := newInboxPreviewEnv(t, treeIdleScreen)
	e.m.letterHold = true
	move := keyClock(e.m)
	_, why := tmuxdesk.ReplyReadiness("  ✻ Working… (esc to interrupt)\n", tmuxdesk.ProgramClaude)
	if !strings.HasPrefix(why, tmuxdesk.WorkingWhy) {
		t.Fatalf("the reason for a working agent is %q", why)
	}
	e.m.startReplyHeld(why)
	e.m.Update(keyMsg("x"))
	for _, line := range []string{e.m.notice} {
		if !strings.HasPrefix(line, "r did nothing: "+tmuxdesk.WorkingWhy+". ") || strings.Contains(line, "wait until") || strings.Contains(line, "show it with Enter") {
			t.Errorf("held line %q", line)
		}
	}
	move(100 * time.Millisecond)
	e.key("esc")
	if want := tmuxdesk.WorkingWhy + ". r was not ready; 1 key typed after it was dropped"; e.m.notice != want {
		t.Errorf("closing line %q, want %q", e.m.notice, want)
	}
}

func TestTheHeldLineFromTheAgentsListForAnAskingAgent(t *testing.T) {
	e := newInboxPreviewEnv(t, treePermScreen)
	e.m.letterHold = true
	move := keyClock(e.m)
	e.pick(t, "arbor-live-one")
	feed(e.m, e.m.agentsAfterKey())
	e.key("r")
	if !e.m.replyHeld.on || e.m.inbox.Open {
		t.Fatalf("r on the list: state %v, inbox %v, line %q", e.m.replyHeld.on, e.m.inbox.Open, e.m.notice)
	}
	if !strings.Contains(e.m.notice, tmuxdesk.AskingWhy) || strings.Contains(e.m.notice, "press a number") || strings.Contains(e.m.notice, "show it with Enter") {
		t.Errorf("held line %q", e.m.notice)
	}
	move(100 * time.Millisecond)
	e.key("1")
	move(100 * time.Millisecond)
	e.key("esc")
	if want := tmuxdesk.AskingWhy + ", so r opened no box; 1 key typed after it was dropped"; e.m.notice != want {
		t.Errorf("closing line %q, want %q", e.m.notice, want)
	}
}
