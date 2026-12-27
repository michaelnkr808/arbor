package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAWorktreeStartUnderTheNameOfAnEarlierOneGetsARecordOfItsOwn(t *testing.T) {
	for _, k := range programs.All() {
		for how, ends := range map[string]bool{"judged ended": true, "not judged ended yet": false} {
			t.Run(k.Name+" "+how, func(t *testing.T) {
				r := newBranchRig(t, tree.RuntimeClaude)
				start := func(pane string, pid int) {
					addWorktreeNodeOnce(r.h.tree, func() {}, AgentStartedMsg{Name: "lyra", Requested: "lyra", Runtime: k.Runtime, Program: k.Program, ProjectID: r.alpha.ID,
						Wt: &WorktreeMade{Path: "/w/" + pane, Branch: "arbor/lyra", Base: "main", Title: "lyra", Pane: pane, PID: pid, Start: "then", Server: "srv"}})
				}
				holding := func(pid int) (hit []*tree.Node) {
					for _, n := range r.h.tree.State().Nodes {
						if n.Type == tree.NodeAgent && n.Process.TmuxPID == pid {
							hit = append(hit, n)
						}
					}
					return hit
				}
				start("%8", 71000)
				start("%8", 71000)
				first := holding(71000)
				if len(first) != 1 {
					t.Fatalf("one start written twice has %d records", len(first))
				}
				if ends {
					first[0].Status = tree.StatusKilled
				}
				start("%9", 72000)
				start("%9", 72000)
				second := holding(72000)
				if len(second) != 1 || second[0].WorktreePath != "/w/%9" || !tracking.LiveClaim(second[0]) {
					t.Fatalf("the second start's records: %+v", second)
				}
				if again := holding(71000); len(again) != 1 || again[0].WorktreePath != "/w/%8" {
					t.Errorf("the first start's record changed: %+v", again)
				}
				if ends {
					if n := tmuxNodeIn(r.h.tree, "lyra"); n == nil || n.ID != second[0].ID {
						t.Errorf("the name stands for %+v, want the running start", n)
					}
					if got := nodesOfKey(r.h.tree, nodeKey(second[0])); len(got) != 2 || got[0].ID != second[0].ID {
						t.Errorf("the row's records do not begin with the running start: %+v", got)
					}
				}
			})
		}
	}
}

func TestAStartIsTakenAsArborsOnlyForANameAnEarlierStartLeft(t *testing.T) {
	k := programs.ByID(programs.IDCodex)
	pane := CodexPane{Name: "lyra", PaneID: "%9", PanePID: 72000, PaneStart: "then", Path: "/p", Runtime: k.Runtime, Found: true, report: "abc", line: []string{k.Program}}
	for name, c := range map[string]struct {
		change func(n *tree.Node, p *CodexPane)
		want   bool
	}{
		"left by an ended start":        {func(n *tree.Node, _ *CodexPane) { n.Status = tree.StatusKilled }, true},
		"its record follows the first":  {func(*tree.Node, *CodexPane) {}, true},
		"no proof":                      {func(_ *tree.Node, p *CodexPane) { p.report = "" }, false},
		"its record holds this process": {func(n *tree.Node, _ *CodexPane) { n.Process.TmuxPID, n.Process.TmuxPane = 72000, "%9" }, false},
		"its record is paused":          {func(n *tree.Node, _ *CodexPane) { n.Paused = true }, false},
		"its record waits for a start":  {func(n *tree.Node, _ *CodexPane) { n.StoppedByRestart = true }, false},
		"its record has no process":     {func(n *tree.Node, _ *CodexPane) { n.Process.TmuxPID = 0 }, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newBranchRig(t, tree.RuntimeClaude)
			n, err := r.h.tree.AddAgentNode(tree.RootID, "lyra", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			n.Kept, n.AgentRuntime, n.ClaudeID = true, k.Runtime, "lyra"
			n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "lyra", "%8", 71000
			p := pane
			c.change(n, &p)
			r.s.agents.CodexPanes = []CodexPane{p}
			e := TreeEntry{Key: k.RowKey("lyra"), Runtime: k.Runtime, TmuxName: "lyra"}
			r.s.startedByKey(&e)
			if e.StartedHere != c.want {
				t.Fatalf("started here %v, want %v", e.StartedHere, c.want)
			}
			if c.want && (e.StartedPID != 72000 || e.StartedPane != "%9" || e.StartedReport.Name != "abc") {
				t.Errorf("the start: %+v", e)
			}
		})
	}
}
