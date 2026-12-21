package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func replacedRecord(first tracking.Proc) *tree.Node {
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "list-1", ResumeID: "conv-1"}
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "x", ID: "%2", First: first}})
	return n
}

func replacedAfterSave(o, f *tree.Node) tracking.Proc {
	st := &tree.TreeState{RootID: "1", Nodes: map[string]*tree.Node{"1.1": o}}
	fresh := &tree.TreeState{RootID: "1", Nodes: map[string]*tree.Node{"1.1": f}}
	mergeFresh(st, fresh, map[string]bool{"1.1": true})
	return tracking.FactsOf("p", st.Nodes["1.1"], false).Replacing
}

func TestAnotherWindowsSaveKeepsTheProcessARestartReplaced(t *testing.T) {
	now := tracking.Proc{PID: 200, Start: "S200"}
	o, f := replacedRecord(now), replacedRecord(now)
	tracking.Replacing(o, tracking.Proc{PID: 100, Start: "S100"})
	if got := replacedAfterSave(o, f); got.PID != 100 || got.Start != "S100" {
		t.Errorf("after another window's save, the process :restart replaced is %+v, want pid 100 S100: keys on its row find no record", got)
	}
}

func TestAnotherWindowsSaveDropsTheReplacedProcessUnlessItHoldsTheSameOne(t *testing.T) {
	now := tracking.Proc{PID: 200, Start: "S200"}
	for _, c := range []struct {
		what      string
		mine, its tracking.Proc
	}{
		{"another process", now, tracking.Proc{PID: 300, Start: "S300"}},
		{"the same pid with another start time", now, tracking.Proc{PID: 200, Start: "S201"}},
		{"a process whose start is unknown here", tracking.Proc{PID: 200}, tracking.Proc{PID: 200}},
		{"a process whose start is unknown in the save", now, tracking.Proc{PID: 200}},
	} {
		o, f := replacedRecord(c.mine), replacedRecord(c.its)
		tracking.Replacing(o, tracking.Proc{PID: 100, Start: "S100"})
		if got := replacedAfterSave(o, f); got.PID != 0 {
			t.Errorf("a save that holds %s: replaced process %+v, want none", c.what, got)
		}
	}
}

func TestAnotherWindowsSaveOfAPausedRecordKeepsItsStoppedProcess(t *testing.T) {
	now := tracking.Proc{PID: 200, Start: "S200"}
	o, f := replacedRecord(now), replacedRecord(now)
	tracking.Stopped(o)
	o.Paused, f.Paused = true, true
	if got := replacedAfterSave(o, f); got != now {
		t.Errorf("after another window's save of the paused record, its stopped process is %+v, want %+v", got, now)
	}
}

func TestAnotherWindowsStopDropsTheReplacedProcess(t *testing.T) {
	now := tracking.Proc{PID: 200, Start: "S200"}
	for _, c := range []struct {
		what string
		set  func(*tree.Node)
	}{
		{"paused", func(n *tree.Node) { n.Paused = true }},
		{"ended", func(n *tree.Node) { n.Status = tree.StatusKilled }},
		{"folded", func(n *tree.Node) { n.Status = tree.StatusFolded }},
		{"stopped by a restart", func(n *tree.Node) { n.StoppedByRestart = true }},
	} {
		o, f := replacedRecord(now), replacedRecord(now)
		tracking.Replacing(o, tracking.Proc{PID: 100, Start: "S100"})
		c.set(f)
		if got := replacedAfterSave(o, f); got.PID != 0 {
			t.Errorf("another window's save of the record it %s: replaced process %+v, want none", c.what, got)
		}
	}
}

func TestAnotherWindowsSaveOfAnAgentThisWindowNeverSavedKeepsTheReplacedProcess(t *testing.T) {
	now := tracking.Proc{PID: 200, Start: "S200"}
	o, f := replacedRecord(now), replacedRecord(now)
	o.ID, f.ID = "1.7", "1.3"
	tracking.Replacing(o, tracking.Proc{PID: 100, Start: "S100"})
	st := &tree.TreeState{RootID: "1", Nodes: map[string]*tree.Node{"1.7": o}}
	fresh := &tree.TreeState{RootID: "1", Nodes: map[string]*tree.Node{"1.3": f}}
	mergeFresh(st, fresh, map[string]bool{})
	if st.Nodes["1.3"] == nil {
		t.Fatalf("the saved twin is not in the tree: %v", st.Nodes)
	}
	if got := tracking.FactsOf("p", st.Nodes["1.3"], false).Replacing; got.PID != 100 || got.Start != "S100" {
		t.Errorf("the saved twin of a node this window never saved: replaced process %+v, want pid 100 S100", got)
	}
}
