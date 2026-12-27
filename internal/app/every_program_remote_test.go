package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func farAgent(k programs.Kind, pane string) machines.Row {
	return machines.Row{ID: k.RowKey("ag"), Project: "far", Runtime: k.Runtime, Pane: pane, Name: "ag", State: "needs you", Warn: true}
}

func farKey(k programs.Kind) string { return "remote:studio:" + k.RowKey("ag") }

func farScene(t *testing.T, k programs.Kind, pane string, answer func(machines.ActRequest) (machines.ActResult, error)) (*guardScene, *actStub) {
	t.Helper()
	g := newGuardScene(t, false)
	withStatuses(g.m, connectedTo("studio", farAgent(k, pane)))
	g.m.Update(windowSize(140, 40))
	g.m.View()
	if answer == nil {
		answer = func(machines.ActRequest) (machines.ActResult, error) {
			return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "done"}, nil
		}
	}
	return g, stubAct(t, answer)
}

func TestEveryProgramsRemoteAgentIsOpenedRepliedToAndClosed(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			g, stub := farScene(t, k, "%412", nil)
			g.pressOn(t, farKey(k), "r", "h", "i", "enter")
			g.pressOn(t, farKey(k), typed("close")...)
			g.pressOn(t, farKey(k), "y")
			sent := stub.sent()
			if len(sent) != 2 || sent[0].req.Act != machines.ActReply || sent[0].req.Text != "hi" || sent[1].req.Act != machines.ActClose {
				t.Fatalf("sent %+v, notice %q", sent, g.m.notice)
			}
			for _, c := range sent {
				if c.req.Pane != "%412" || c.req.ID != k.RowKey("ag") {
					t.Errorf("%+v", c.req)
				}
			}
			before := len(g.viewers.opened)
			g.pressOn(t, farKey(k), "enter")
			if len(g.viewers.opened) != before+1 {
				t.Errorf("Enter opened nothing: %q", g.m.notice)
			}
		})
	}
}

func TestAOnARemoteAgentFollowsTheTable(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			g, stub := farScene(t, k, "%412", nil)
			g.pressOn(t, farKey(k), "A")
			if k.Has(programs.NumberedAnswers) {
				if n := len(stub.sent()); n != 1 {
					t.Errorf("%d requests, notice %q", n, g.m.notice)
				}
				return
			}
			if len(stub.sent()) != 0 || g.m.notice != k.Lacks(programs.NumberedAnswers) {
				t.Errorf("%d requests, notice %q", len(stub.sent()), g.m.notice)
			}
		})
	}
}

func TestAnOlderArborThatSendsNoPaneIsToldToUpdate(t *testing.T) {
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		t.Run(k.Name, func(t *testing.T) {
			g, stub := farScene(t, k, "", nil)
			for _, keys := range [][]string{{"enter"}, {"r"}, {"A"}, typed("close")} {
				g.pressOn(t, farKey(k), keys...)
				if !strings.HasPrefix(g.m.notice, "Update Arbor there: studio's Arbor") || !strings.Contains(g.m.notice, k.Name) {
					t.Errorf("%q: notice %q", keys, g.m.notice)
				}
			}
			g.m.notice = ""
			g.m.remoteInboxKey(farKey(k), "r")
			if !strings.HasPrefix(g.m.notice, "Update Arbor there") {
				t.Errorf("r in the inbox: %q", g.m.notice)
			}
			if len(stub.sent()) != 0 || g.m.remote.open() {
				t.Errorf("sent %+v, open %v", stub.sent(), g.m.remote.open())
			}
		})
	}
}
