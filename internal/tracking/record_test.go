package tracking

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// WriteProcess writes the fields older readers use (the start read at the
// write, never left empty for a later poll: case "record without a start time" in agent-tracking.md) and the identity
// the rule binds by; FactsOf reads it back.
func TestARecordWrittenByArborCarriesItsIdentity(t *testing.T) {
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ResumeID: "c1", Process: tree.Process{ClaudeStart: "old"}}
	at := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	WriteProcess(n, Written{Pane: Pane{Server: "srv1", Session: "fa", ID: "%3", First: Proc{PID: 300, Start: "S300"}}, At: at})
	if n.Process.TmuxSession != "fa" || n.Process.TmuxPane != "%3" || n.Process.TmuxPID != 300 || n.Process.ClaudeStart != "S300" {
		t.Errorf("the old fields: %+v", n)
	}
	f := FactsOf("p", n, false)
	want := RecordFacts{Project: "p", Node: "1.1", Live: true, Direct: true, Claude: Proc{300, "S300"}, FirstClaudeSeen: true,
		Pane: Pane{"srv1", "fa", "%3", Proc{300, "S300"}}, Written: at, Conv: "c1"}
	if f.Project != want.Project || f.Node != want.Node || f.Live != want.Live || f.Direct != want.Direct || f.Claude != want.Claude ||
		f.Pane != want.Pane || !f.Written.Equal(want.Written) || f.Conv != want.Conv || f.Legacy || f.IdentityUnknown || !f.FirstClaudeSeen {
		t.Errorf("facts = %+v\nwant    %+v", f, want)
	}
	// ps could not read it: written with its identity unknown.
	WriteProcess(n, Written{Pane: Pane{Server: "srv1", Session: "fa", ID: "%4", First: Proc{PID: 301}}, At: at})
	if f := FactsOf("p", n, false); !f.IdentityUnknown || f.Claude.Known() || f.Legacy {
		t.Errorf("identity unknown: %+v", f)
	}
	// Learnt from a binding (row 6b): known from then on.
	Learn(n, Proc{301, "S301"}, "")
	if f := FactsOf("p", n, false); f.IdentityUnknown || f.Claude != (Proc{301, "S301"}) || f.Pane.Server != "srv1" {
		t.Errorf("after Learn: %+v", f)
	}
	ClearProcess(n)
	if n.Process.TmuxSession != "" || n.Process.TmuxPID != 0 || n.Process.AgentPID != 0 || n.Process.ProcServer != "" || n.Process.ProcAt != 0 {
		t.Errorf("after ClearProcess: %+v", n)
	}
}

// Records of earlier builds: with a start a poll read, they bind by it; with
// none, they are legacy records (row 6a).
func TestFactsOfOlderRecords(t *testing.T) {
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, Process: tree.Process{TmuxSession: "fa", TmuxPane: "%3", TmuxPID: 300, ClaudeStart: "S300"}}
	if f := FactsOf("p", n, true); f.Legacy || f.Claude != (Proc{300, "S300"}) || f.ServerChanged {
		t.Errorf("with a start: %+v", f)
	}
	n.Process.ClaudeStart = ""
	if f := FactsOf("p", n, true); !f.Legacy || !f.ServerChanged || f.Claude.Known() {
		t.Errorf("without one: %+v", f)
	}
	out := &tree.Node{ID: "1.2", Type: tree.NodeAgent, Outside: true, Process: tree.Process{ClaudePID: 500, ClaudeStart: "S500", TmuxSession: "plain", TmuxPane: "%9", TmuxPID: 490}}
	if f := FactsOf("p", out, false); f.Direct || f.Claude != (Proc{500, "S500"}) || f.Pane.First != (Proc{490, ""}) {
		t.Errorf("an outside record: %+v", f)
	}
	for name, change := range map[string]func(*tree.Node){
		"paused":               func(n *tree.Node) { n.Paused = true },
		"stopped by a restart": func(n *tree.Node) { n.StoppedByRestart = true },
		"ended by the owner":   func(n *tree.Node) { n.EndedByYou = true },
		"ended":                func(n *tree.Node) { n.Status = tree.StatusKilled },
		"folded":               func(n *tree.Node) { n.Status = tree.StatusFolded },
	} {
		m := *n
		change(&m)
		if FactsOf("p", &m, false).Live {
			t.Errorf("%s: a live claim", name)
		}
	}
}

// A record written while ps could not read its process is "identity
// unknown": no stop key acts on it (only while it has a live claim, and only
// a record of an agent Arbor started), until a poll's binding reads it
// (Learn).
func TestIdentityUnknown(t *testing.T) {
	n := &tree.Node{ID: "1.1", Type: tree.NodeAgent}
	WriteProcess(n, Written{Pane: Pane{Server: "srv1", Session: "fa", ID: "%3", First: Proc{PID: 300}}, At: t0})
	if !IdentityUnknown(n) {
		t.Fatalf("a record written with no start: %+v", n)
	}
	n.Process.ProcUnknown = false
	if IdentityUnknown(n) {
		t.Error("a record not marked unknown counts as unknown")
	}
	n.Process.ProcUnknown = true
	n.Paused = true
	if IdentityUnknown(n) {
		t.Error("a paused record counts as unknown: w must resume it")
	}
	n.Paused = false
	Learn(n, Proc{300, "S300"}, "srv1")
	if IdentityUnknown(n) {
		t.Error("a record that learned its process is still unknown")
	}
}
