package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/machines"
)

func TestReplyAndAnswerOnARemoteInboxItemGoThroughThatComputer(t *testing.T) {
	r := newRemoteNotifyScene(t)
	stub := stubAct(t, func(req machines.ActRequest) (machines.ActResult, error) {
		switch req.Act {
		case machines.ActPrompt:
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "alpha asks", Block: "Go on?\n1. Yes\n2. No",
				Options: []machines.ActOption{{Number: 1, Label: "Yes"}, {Number: 2, Label: "No"}}}, nil
		case machines.ActAnswer:
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "answered alpha: Yes"}, nil
		}
		return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "sent to alpha"}, nil
	})
	r.set(r.studio(machines.Connected, "needs you"))
	tabFeed(r.m)
	r.m.inbox.Point("agent:remote:studio:claude:a")
	tmuxBefore, sideBefore, homeBefore := len(r.tmuxCalls(t)), len(r.side.calls), homeState(t, r.home)
	press := func(keys ...string) {
		for _, k := range keys {
			_, cmd := r.m.Update(keyOf(k))
			settleKey(r.m, cmd, 0)
		}
	}
	press("r")
	if r.m.remote.mode != remoteReply || r.m.notice == "That works on studio itself." {
		t.Fatalf("r on the inbox item: mode %v, notice %q", r.m.remote.mode, r.m.notice)
	}
	if screen := ansi.Strip(r.m.View()); !strings.Contains(screen, "Reply to alpha on studio") {
		t.Fatalf("the box is not drawn:\n%s", screen)
	}
	press("o", "k", "enter")
	press("A")
	if r.m.remote.mode != remoteAnswer {
		t.Fatalf("A on the inbox item: mode %v, notice %q", r.m.remote.mode, r.m.notice)
	}
	if screen := ansi.Strip(r.m.View()); !strings.Contains(screen, "1. Yes") {
		t.Fatalf("the question is not drawn:\n%s", screen)
	}
	r.m.gate.quiet, r.m.letterHold = true, false
	press("1")
	calls := stub.sent()
	if len(calls) != 3 || calls[0].req.Act != machines.ActReply || calls[0].req.Text != "ok" || calls[1].req.Act != machines.ActPrompt ||
		calls[2].req.Act != machines.ActAnswer || calls[2].req.Choice != 1 {
		t.Fatalf("the requests: %+v", calls)
	}
	for _, c := range calls {
		if c.req.ID != "claude:a" || c.machine.Name != "studio" {
			t.Fatalf("a request for another agent: %+v", c)
		}
	}
	if r.m.notice != "On studio: answered alpha: Yes" || !r.m.inbox.Open {
		t.Fatalf("after: notice %q, inbox open %v", r.m.notice, r.m.inbox.Open)
	}
	for _, c := range r.tmuxCalls(t)[tmuxBefore:] {
		if len(c) == 0 || c[0] != "list-keys" {
			t.Fatalf("a local tmux call: %v", c)
		}
	}
	if touchesLocal(nil, r.side.calls[sideBefore:]) || homeState(t, r.home) != homeBefore {
		t.Fatalf("something local was touched: %v", r.side.calls[sideBefore:])
	}
}
