package tracking

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestCopyRecordKeepsTheReplacedProcessOnlyForTheSameKnownProcess(t *testing.T) {
	now := Proc{200, "S200"}
	mk := func(p Proc) *tree.Node {
		n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "list-1", ResumeID: "c1"}
		WriteProcess(n, Written{Pane: Pane{Server: "srv", Session: "x", ID: "%2", First: p}})
		return n
	}
	for _, c := range []struct {
		what      string
		mine, its Proc
		want      Proc
	}{
		{"the same process", now, now, Proc{100, "S100"}},
		{"another process", now, Proc{300, "S300"}, Proc{}},
		{"the same pid with another start time", now, Proc{200, "S201"}, Proc{}},
		{"a start unknown here", Proc{PID: 200}, Proc{PID: 200}, Proc{}},
		{"a start unknown in the copy", now, Proc{PID: 200}, Proc{}},
	} {
		dst, src := mk(c.mine), mk(c.its)
		Replacing(dst, Proc{100, "S100"})
		CopyRecord(dst, src)
		if got := (Proc{dst.Process.ReplacedPID, dst.Process.ReplacedStart}); got != c.want {
			t.Errorf("copy of a record that holds %s: replaced %+v, want %+v", c.what, got, c.want)
		}
		if dst.Process.ClaudePID != src.Process.ClaudePID || dst.Process.ClaudeStart != src.Process.ClaudeStart {
			t.Errorf("copy of a record that holds %s: process %+v, want the copy's %+v", c.what, dst.Process, src.Process)
		}
	}
	dst, src := mk(now), mk(now)
	Replacing(dst, Proc{100, "S100"})
	Replacing(src, Proc{150, "S150"})
	CopyRecord(dst, src)
	if got := (Proc{dst.Process.ReplacedPID, dst.Process.ReplacedStart}); got != (Proc{150, "S150"}) {
		t.Errorf("copy of a record that notes its own replaced process: %+v, want the copy's", got)
	}
}

func TestCopyRecordDropsTheReplacedProcessOfARecordAnotherWindowStopped(t *testing.T) {
	now := Proc{200, "S200"}
	mk := func() *tree.Node {
		n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ClaudeID: "list-1", ResumeID: "c1"}
		WriteProcess(n, Written{Pane: Pane{Server: "srv", Session: "x", ID: "%2", First: now}})
		return n
	}
	for _, c := range []struct {
		what string
		set  func(*tree.Node)
	}{
		{"paused", func(n *tree.Node) { n.Paused = true }},
		{"stopped by a restart", func(n *tree.Node) { n.StoppedByRestart = true }},
		{"ended", func(n *tree.Node) { n.Status = tree.StatusKilled }},
		{"folded", func(n *tree.Node) { n.Status = tree.StatusFolded }},
		{"ended by you", func(n *tree.Node) { n.EndedByYou = true }},
	} {
		dst, src := mk(), mk()
		Replacing(dst, Proc{100, "S100"})
		c.set(src)
		CopyRecord(dst, src)
		if dst.Process.ReplacedPID != 0 {
			t.Errorf("copy of the record %s by another window: replaced pid %d, want none", c.what, dst.Process.ReplacedPID)
		}
		dst, src = mk(), mk()
		c.set(dst)
		c.set(src)
		Stopped(dst)
		CopyRecord(dst, src)
		if got := (Proc{dst.Process.ReplacedPID, dst.Process.ReplacedStart}); got != now {
			t.Errorf("copy of a record this window already knew %s: replaced %+v, want %+v", c.what, got, now)
		}
	}
}
