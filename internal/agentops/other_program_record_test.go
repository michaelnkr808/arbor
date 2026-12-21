package agentops

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func otherProgramRecord(t *testing.T, h *fakeHost, k programs.Kind, name string) *tree.Node {
	t.Helper()
	n, err := h.tree.AddAgentNode(tree.RootID, "branch: "+name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.AgentRuntime, n.WorktreePath = true, k.Runtime, "/home/worktrees/p1/"+name
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: h.server, Session: name, ID: "%7", First: tracking.Proc{PID: 700, Start: "S700"}}, At: time.Now().Add(-time.Minute)})
	return n
}

func listedOther(k programs.Kind, name string) AgentEntry {
	return AgentEntry{Key: k.RowKey(name), Runtime: k.Runtime, ID: name, Name: name, State: "idle", TmuxName: name, Worktree: "/home/worktrees/p1/" + name}
}

func keptAlone(t *testing.T, h *fakeHost, n *tree.Node) {
	t.Helper()
	agents := 0
	for _, o := range h.tree.State().Nodes {
		if o.Type == tree.NodeAgent {
			agents++
		}
	}
	if n.Status == tree.StatusKilled || agents != 1 || len(h.events) != 0 {
		t.Fatalf("status %s, %d agent records, log %v", n.Status, agents, h.events)
	}
}

// A record of another program that a resume started again (startedAs) is
// known by its program's row key and follows the pane it lists under.
func TestAnotherProgramStartedAgainKeepsItsRecordWhileItRuns(t *testing.T) {
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		t.Run(k.Runtime, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			n := otherProgramRecord(t, h, k, "wt-a")
			startedAs(n, "wt-a-2")
			if n.LiveKey != k.RowKey("wt-a-2") || n.ClaudeID != "wt-a-2" {
				t.Fatalf("started again as key %q id %q", n.LiveKey, n.ClaudeID)
			}
			polled(h, listedOther(k, "wt-a-2"))
			syncTimes(st, 6)
			keptAlone(t, h, n)
			polled(h)
			syncTimes(st, 4)
			if n.Status != tree.StatusKilled || len(h.events) != 1 {
				t.Errorf("its pane is gone: status %s, log %v", n.Status, h.events)
			}
		})
	}
}

func TestAClaudeCodeRecordStartedAgainIsStillKnownByItsTmuxKey(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	n := otherProgramRecord(t, h, programs.ByRuntime(tree.RuntimeClaude), "wt-c")
	startedAs(n, "wt-c-2")
	if n.LiveKey != "tmux:wt-c-2" || n.ClaudeID != "tmux:wt-c-2" {
		t.Errorf("started again as key %q id %q", n.LiveKey, n.ClaudeID)
	}
}

// A record an earlier build wrote with the tmux key for another program's
// worktree start is saved without that key (it lives in memory only): read
// back after an upgrade, it is known by its program's row key and found.
func TestAnEarlierBuildsWorktreeRecordOfAnotherProgramIsFoundAfterAnUpgrade(t *testing.T) {
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		t.Run(k.Runtime, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			n := otherProgramRecord(t, h, k, "wt-b")
			n.LiveKey, n.ClaudeID = "tmux:wt-b", "wt-b"
			saved, err := json.Marshal(n)
			if err != nil {
				t.Fatal(err)
			}
			var back tree.Node
			if err := json.Unmarshal(saved, &back); err != nil {
				t.Fatal(err)
			}
			n.LiveKey = back.LiveKey
			if got := tracking.RecordKey(n); got != k.RowKey("wt-b") {
				t.Fatalf("read back as %q", got)
			}
			polled(h, listedOther(k, "wt-b"))
			syncTimes(st, 6)
			keptAlone(t, h, n)
		})
	}
}
