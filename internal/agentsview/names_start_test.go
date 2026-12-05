package agentsview

import (
	"context"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Every start takes its tmux name from the name table (agent-tracking.md, "Names a record
// keeps"): a new agent never the name a record keeps (here one stopped by a
// restart, waiting for R), wherever it starts; a start again its own name,
// unless another record holds it too.
func TestEveryStartChecksTheNameTable(t *testing.T) {
	keeps := func(r *branchRig) {
		t.Helper()
		keep, err := r.h.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		keep.ClaudeID, keep.Process.TmuxSession, keep.StoppedByRestart = "term-k", "keen", true
		r.s.RefreshNameClaims()
	}
	n := newBranchRig(t, tree.RuntimeClaude)
	keeps(n)
	// A new agent in a worktree of its own (the c picker).
	n.run(t, n.s.startAgentInWorktree(&wherePlan{Choice: AgentChoice{Kind: ChoicePlain}, Name: "keen", Base: "main"}))
	if len(n.opts) != 1 || n.opts[0].Name != "keen-2" {
		t.Fatalf("a new agent in a worktree started as %+v, want keen-2", n.opts)
	}
	// A new agent in the project folder (the c picker, ^F).
	n.run(t, n.s.startAgentWith(tmuxdesk.StartOptions{Name: "keen", Dir: n.alpha.Path}, n.alpha.ID, "", false, ""))
	if len(n.opts) != 2 || n.opts[1].Name != "keen-2" {
		t.Errorf("a plain start: %+v", n.opts)
	}

	r, calls := resumeRig(t)
	keeps(r)

	// The agent itself started again (w, :restart, :close, R): its own name.
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "keen", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[0]; o.Name != "keen" {
		t.Errorf("a start again of the record that holds the name: %q, want keen", o.Name)
	}
	// Two records hold it (a new agent took it in an earlier build): a start
	// again takes the next free one.
	other, err := r.h.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	other.ClaudeID, other.Process.TmuxSession = "term-o", "keen"
	r.s.RefreshNameClaims()
	if _, err := r.s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sess-1", r.alpha.Path, "keen", false); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[1]; o.Name != "keen-2" {
		t.Errorf("a start again of a name two records hold: %q, want keen-2", o.Name)
	}
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{ID: "sess-1", Dir: r.alpha.Path, Name: "keen"}); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[2]; o.Name != "keen-2" {
		t.Errorf("R of a name two records hold: %q, want keen-2", o.Name)
	}
}
