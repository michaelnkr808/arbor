package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func leftEntry(k programs.Kind, name, conv string, pid int, start string) AgentEntry {
	e := AgentEntry{Key: k.RowKey(name), Runtime: k.Runtime, ID: name, Name: name, State: "idle", TmuxName: name, Worktree: "/work/one"}
	if k.IsClaudeCode() {
		e.Key, e.ID = k.RowKey("term-"+conv), "term-"+conv
		e.PID, e.ProcStart, e.SessionID, e.Pane, e.Cwd = pid, start, conv, "%1", "/work/one"
		return e
	}
	e.ListedPane, e.ListedPanePID, e.ListedPaneStart = "%1", pid, start
	return e
}

func endElsewhere(h *fakeHost, n *tree.Node) {
	n.EndedByYou, n.Kept, n.Status, n.ResumeID = true, true, tree.StatusKilled, ""
	tracking.Unadopt(n)
	tracking.ClearProcess(n)
	h.book.NoteLeft(h.tree)
}

func liveAgents(h *fakeHost) (live []*tree.Node) {
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && tracking.LiveClaim(n) {
			live = append(live, n)
		}
	}
	return live
}

func TestAnAgentThePersonEndedGetsNoNewRecordFromAnOldList(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			e := leftEntry(k, "keen", "conv-a", 4100, startA)
			other := leftEntry(k, "bold", "conv-b", 4200, startB)
			polled(h, e, other)
			st.SyncClaudeNodes(time.Now())
			if len(liveAgents(h)) != 2 {
				t.Fatalf("%d records before", len(liveAgents(h)))
			}
			began := time.Now()
			endElsewhere(h, nodeWithKey(t, h, e.Key))
			for range 3 {
				st.SyncClaudeNodes(began)
			}
			if live := liveAgents(h); len(live) != 1 || live[0].Title != "bold" {
				t.Fatalf("after old lists: %+v", live)
			}
			st.SyncClaudeNodes(time.Now())
			if len(liveAgents(h)) != 2 {
				t.Errorf("a list read after the end shows the process, and it has no record")
			}
		})
	}
}

func TestAListReadAfterTheEndGivesTheProcessItsRecordAtOnce(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			e := leftEntry(k, "keen", "conv-a", 4100, startA)
			polled(h, e)
			st.SyncClaudeNodes(time.Now())
			endElsewhere(h, nodeWithKey(t, h, e.Key))
			st.SyncClaudeNodes(time.Now().Add(time.Millisecond))
			if len(liveAgents(h)) != 1 {
				t.Errorf("%d live records, want 1", len(liveAgents(h)))
			}
		})
	}
}

func TestAReloadBeforeTheEndDoesNotCountAsTheEnd(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			e := leftEntry(k, "keen", "conv-a", 4100, startA)
			polled(h, e)
			st.SyncClaudeNodes(time.Now())
			n := nodeWithKey(t, h, e.Key)
			if !k.IsClaudeCode() {
				n.Outside = false
				n.Process.TmuxPID, n.Process.PaneStart = 4100, startA
				n.Process.AgentPID, n.Process.AgentStart = 4101, startB
			}
			h.book.NoteLeft(h.tree)
			time.Sleep(2 * time.Millisecond)
			began := time.Now()
			time.Sleep(2 * time.Millisecond)
			endElsewhere(h, n)
			st.SyncClaudeNodes(began)
			if live := liveAgents(h); len(live) != 0 {
				t.Errorf("back from a list read before the end: %+v", live[0])
			}
		})
	}
}

func TestAnotherProcessGetsItsRecordAtOnceBesideAnEndedAgent(t *testing.T) {
	for _, k := range programs.All() {
		for what, now := range map[string]AgentEntry{
			"the conversation opened again":        leftEntry(k, "keen", "conv-a", 4300, startB),
			"another agent of its name and folder": leftEntry(k, "keen", "conv-c", 4300, startB),
			"another agent of its folder":          leftEntry(k, "bold", "conv-c", 4300, startB),
		} {
			t.Run(k.ID+"/"+what, func(t *testing.T) {
				st, h := newState(t, newFakeProvider("x"))
				e := leftEntry(k, "keen", "conv-a", 4100, startA)
				polled(h, e)
				st.SyncClaudeNodes(time.Now())
				began := time.Now()
				endElsewhere(h, nodeWithKey(t, h, e.Key))
				polled(h, now)
				st.SyncClaudeNodes(began)
				if len(liveAgents(h)) != 1 {
					t.Errorf("%d live records, want its own", len(liveAgents(h)))
				}
			})
		}
	}
}

func TestDInThisWindowIsNotUndoneByAPollUnderWay(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			e := leftEntry(k, "keen", "conv-a", 4100, startA)
			polled(h, e)
			st.SyncClaudeNodes(time.Now())
			began := time.Now()
			st.finishDelete(nodeWithKey(t, h, e.Key), "")
			st.SyncClaudeNodes(began)
			if live := liveAgents(h); len(live) != 0 {
				t.Errorf("deleted here and back from a poll that began before: %+v", live[0])
			}
		})
	}
}
