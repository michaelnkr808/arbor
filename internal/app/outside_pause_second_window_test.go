package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func pauseOutsideInB(t *testing.T, e *deskEnv) {
	t.Helper()
	outsideInB(t, e)
	cursorOnAgent(t, e, "out-agent", e.b)
	press(e.m, "w")
	if !e.m.tv.StopPending() {
		t.Fatalf("w did not ask about the hand-started agent; notice %q", e.m.notice)
	}
	e.m.View()
	runFlow(e.m, pressCmd(e.m, "y"))
	if n := outsideNode(t, e); n == nil || !n.Paused {
		t.Fatalf("window 1 did not pause it: %+v (notice %q)", n, e.m.notice)
	}
	s := interactive("bbbb0001", "beta-tmux", e.b.Path, 500, "idle", "idle")
	s.SessionID = "sess-beta"
	e.listing(working("a0000001", "alpha", e.a.Path), s)
	e.poll(t)
}

func reopen(t *testing.T, e *deskEnv) {
	t.Helper()
	m := openModel(t, e.ws, e.a, e.userHome)
	m.EnableClaude(e.client())
	m.agents.Inner().PollEvery = e.m.agents.Inner().PollEvery
	m.EnableDesk(e.desk)
	e.m = m
	e.poll(t)
	e.poll(t)
	oneOnAt(e.m, 100, 40)
	e.m.showViewRaw(common.ViewAgents)
	e.m.notice = ""
}

func rowsOfConversation(e *deskEnv, conv string) []string {
	var out []string
	for _, r := range e.m.agents.AgentRows() {
		if r.ProjectID != e.b.ID || r.Head {
			continue
		}
		if r.Session != nil && r.Session.SessionID == conv {
			out = append(out, r.Key+" "+r.State)
			continue
		}
		if r.NodeID != "" {
			if n := e.m.stores[e.b.ID].tree.Get(r.NodeID); n != nil && n.ResumeID == conv {
				out = append(out, r.Key+" "+r.State)
			}
		}
	}
	return out
}

func TestAHandStartedAgentPausedInOneWindowHasARowInTheOther(t *testing.T) {
	e := ownScene(t)
	outsideInB(t, e)
	cursorOnAgent(t, e, "out-agent", e.b)
	press(e.m, "w")
	if !e.m.tv.StopPending() {
		t.Fatalf("w did not ask about the hand-started agent; notice %q", e.m.notice)
	}
	e.m.View()
	runFlow(e.m, pressCmd(e.m, "y"))
	if n := outsideNode(t, e); n == nil || !n.Paused {
		t.Fatalf("window 1 did not pause it: %+v (notice %q)", n, e.m.notice)
	}

	var saved *tree.Node
	for _, n := range onDisk(t, e.ws, e.b).State().Nodes {
		if n.Type == tree.NodeAgent && n.ResumeID == "sess-out" {
			saved = n
		}
	}
	if saved == nil || !saved.Paused {
		t.Errorf("the paused record is not in %s's session file, so another window has nothing to read: %+v", e.b.Name, saved)
	}

	two := openModel(t, e.ws, e.b, realDir(t))
	two.agents.FlushHistory()
	found := false
	for _, r := range two.agents.AgentRows() {
		if r.State == "paused" {
			found = true
		}
	}
	if !found {
		t.Errorf("the second window shows no paused row for the hand-started agent")
	}
}

func TestAPausedHandStartedAgentIsStillThereAfterAReopenAndWResumesIt(t *testing.T) {
	e := ownScene(t)
	pauseOutsideInB(t, e)
	reopen(t, e)
	if rows := rowsOfConversation(e, "sess-out"); len(rows) != 1 {
		t.Fatalf("after a reopen the paused agent has rows %v, want one", rows)
	}
	asked := restoreWorld(t, e.m, map[string]string{"sess-out": e.b.Path})
	cursorOnAgent(t, e, "out-agent", e.b)
	runFlow(e.m, pressCmd(e.m, "w"))
	if len(*asked) != 1 || (*asked)[0].Resume != "sess-out" || (*asked)[0].Dir != e.b.Path {
		t.Fatalf("w after a reopen started %+v, want the conversation sess-out in %s (notice %q)", *asked, e.b.Path, e.m.notice)
	}
	n := conversationNode(onDisk(t, e.ws, e.b), "sess-out")
	if n == nil || n.Paused {
		t.Errorf("the record after the resume: %+v (notice %q)", n, e.m.notice)
	}
}

func TestDRemovesAPausedHandStartedAgentForGood(t *testing.T) {
	e := ownScene(t)
	pauseOutsideInB(t, e)
	reopen(t, e)
	cursorOnAgent(t, e, "out-agent", e.b)
	press(e.m, "d")
	if !e.m.tv.StopPending() {
		t.Fatalf("d asked nothing; notice %q", e.m.notice)
	}
	e.m.View()
	runFlow(e.m, pressCmd(e.m, "y"))
	if n := conversationNode(onDisk(t, e.ws, e.b), "sess-out"); n != nil {
		t.Fatalf("d left the record on disk: %+v (notice %q)", n, e.m.notice)
	}
	reopen(t, e)
	if rows := rowsOfConversation(e, "sess-out"); len(rows) != 0 {
		t.Errorf("after d and a reopen the agent still has rows %v", rows)
	}
}
