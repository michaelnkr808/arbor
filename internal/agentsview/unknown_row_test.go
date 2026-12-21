package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestARunningRecordOfAnUnknownProgramGetsItsOwnRow(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(n *tree.Node)
		row  bool
	}{
		{"running", func(*tree.Node) {}, true},
		{"ended", func(n *tree.Node) { n.Status = tree.StatusKilled }, false},
		{"folded", func(n *tree.Node) { n.Status = tree.StatusFolded }, false},
		{"forgotten", func(n *tree.Node) { n.EndedByYou = true }, false},
		{"a Claude record", func(n *tree.Node) { n.AgentRuntime = "claude" }, false},
		{"a Codex record", func(n *tree.Node) { n.AgentRuntime = "codex" }, false},
		{"an OpenCode record", func(n *tree.Node) { n.AgentRuntime = "opencode" }, false},
	} {
		tm := tree.NewManager("Root")
		n, err := tm.AddAgentNode(tree.RootID, "a task", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.AgentRuntime, n.Process.TmuxSession = "zzz", "keen"
		c.set(n)
		rows := arborRows(ProjectTree{ID: "p", Tree: tm})
		if !c.row {
			if len(rows) != 0 {
				t.Errorf("%s: rows %+v", c.name, rows)
			}
			continue
		}
		if len(rows) != 1 {
			t.Fatalf("%s: rows %+v", c.name, rows)
		}
		r := rows[0]
		if r.Name != "keen" || r.State != UnseenWords || !r.Dim || r.Mark != "zzz · unknown program" || r.Key != NodeRowKey("p", n.ID) || r.RecordRuntime != "zzz" {
			t.Errorf("%s: row %+v", c.name, r)
		}
		if got := listState(r); got != ListUnknown {
			t.Errorf("%s: list state %q", c.name, got)
		}
	}
}
