package setupscan

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The setup scan reads only the records the tracking rule binds by their
// process (Claude Code's), as every other Index does: a Codex agent's record
// or a record of a program Arbor does not know never claims a Claude session.
func TestSetupScanReadsOnlyRecordsBoundByProcess(t *testing.T) {
	ws := workspace.Open(t.TempDir())
	p, err := ws.AddProject(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := tree.NewManager("root")
	want := map[string]bool{}
	for _, word := range []string{"", tree.RuntimeClaude, tree.RuntimeCodex, "zzz"} {
		n, err := m.AddAgentNode(m.State().RootID, "a-"+word, tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.Kept, n.AgentRuntime = "id-"+word, true, word
		want[n.ID] = word == "" || word == tree.RuntimeClaude
	}
	if err := tree.Save(ws.SessionPath(p.ID), m.State()); err != nil {
		t.Fatal(err)
	}
	rec := readRecords(ws, &Report{})
	got := map[string]bool{}
	for _, f := range rec.facts {
		got[f.Node] = true
	}
	for id, in := range want {
		if got[id] != in {
			t.Errorf("node %s: read %v, want %v", id, got[id], in)
		}
	}
}
