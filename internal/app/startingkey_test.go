package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnotherWindowsListingOfARestartLeavesThisWindowsStartingRowItsRecord(t *testing.T) {
	now := tracking.Proc{PID: 200, Start: "S200"}
	record := func() *tree.Node {
		n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ResumeID: "conv-1", ClaudeID: "tmux:x", LiveKey: "tmux:x"}
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "x", ID: "%2", First: now}})
		return n
	}
	o, f := record(), record()
	f.ClaudeID, f.LiveKey = "list-2", ""
	st := &tree.TreeState{RootID: "1", Nodes: map[string]*tree.Node{"1.1": o}}
	fresh := &tree.TreeState{RootID: "1", Nodes: map[string]*tree.Node{"1.1": f}}
	mergeFresh(st, fresh, map[string]bool{"1.1": true})
	if n := tracking.StartingRecord(st.Nodes, "tmux:x"); n == nil || n.ID != "1.1" {
		t.Errorf("after another window saved the listing of the restarted x, this window's starting row of x finds %v, want record 1.1 (w says Arbor has no record of it)", n)
	}

	o, f = record(), record()
	f.ClaudeID, f.LiveKey = "list-3", ""
	tracking.WriteProcess(f, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "x", ID: "%2", First: tracking.Proc{PID: 300, Start: "S300"}}})
	st = &tree.TreeState{RootID: "1", Nodes: map[string]*tree.Node{"1.1": o}}
	fresh = &tree.TreeState{RootID: "1", Nodes: map[string]*tree.Node{"1.1": f}}
	mergeFresh(st, fresh, map[string]bool{"1.1": true})
	if got := st.Nodes["1.1"].LiveKey; got != "" {
		t.Errorf("after another window started x again, this window's row key %q stayed on the record, want none", got)
	}
}
