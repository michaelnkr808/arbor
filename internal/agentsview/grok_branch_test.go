package agentsview

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const gkNamed = "6f1e2d3c-1111-4abc-8def-0123456789ab"

func gkBranchRig(t *testing.T) *branchRig {
	t.Helper()
	grokOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	p, err := r.h.tree.AddAgentNode(tree.RootID, "gk1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	p.Kept, p.BaseBranch, p.AgentRuntime, p.ClaudeID, p.ResumeID = true, "main", "grok", "gk1", gkNamed
	p.Process.TmuxSession, p.AgentModel, p.AgentEffort, p.AgentRole = "gk1", "grok-4.7", "high", "Gx"
	r.s.agents.BasicPanes = []CodexPane{{Name: "gk1", Path: r.alpha.Path, PaneID: "%2", Runtime: "grok"}}
	r.parent = p
	return r
}

func TestAGrokBuildAgentBranchesWithNoSessionIDOfArbors(t *testing.T) {
	r := gkBranchRig(t)
	r.branch(t, "try the other way")
	if got := strings.Join(r.g.calls, ","); got != "snapshot,slug,worktree:snap123,start,started" {
		t.Fatalf("order = %q, notice %q", got, r.h.notice)
	}
	o := r.opts[0]
	if o.Program != "grok" || o.Fork == nil || o.Fork.From != gkNamed || o.Fork.Instruction != "try the other way" || o.Fork.Pane != "%2" {
		t.Fatalf("opts = %+v", o)
	}
	if o.SessionID != "" || o.Resume != "" || len(o.Args) != 0 || o.PromptFile != "" || o.Model != "grok-4.7" || o.Effort != "high" || o.SkipPermissions {
		t.Errorf("opts = %+v", o)
	}
	kids := r.h.tree.Children(r.parent.ID)
	if len(kids) != 1 {
		t.Fatalf("children = %d", len(kids))
	}
	k := kids[0]
	if k.AgentRuntime != "grok" || k.ResumeID != "" || !tracking.CopyUnproven(k) || r.parent.ResumeID != gkNamed {
		t.Errorf("child %+v, parent's session %q", k, r.parent.ResumeID)
	}
	if st := r.s.agents.Started[o.Name]; st.Conv != "" || st.Role != "Gx" || st.Effort != "high" || st.Model != "grok-4.7" {
		t.Errorf("started %+v", st)
	}
	r.s.agents.BasicPanes = append(r.s.agents.BasicPanes, CodexPane{Name: o.Name, Path: o.Dir, PaneID: "%7", Runtime: "grok"})
	if cmd := r.s.BeginAgentBranch(r.s.host.Project(), k); cmd != nil || r.h.notice != tracking.CopyUnprovenReason(programs.ByID(programs.IDGrok)) {
		t.Errorf("a branch of a branch not known yet: %q", r.h.notice)
	}
}

func TestABusyGrokBuildAgentIsNotBranched(t *testing.T) {
	for why, want := range map[string]string{
		tmuxdesk.GrokWorkingWhy: "Grok Build is working right now, so the agent is not branched; branch it once it is idle",
		tmuxdesk.GrokAsksWhy:    "The agent is not branched while it is not idle at its box (" + tmuxdesk.GrokAsksWhy + "); branch it once it is idle",
	} {
		r := gkBranchRig(t)
		r.s.agents.BasicPanes[0].NotIdle = why
		if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil || r.h.notice != want || len(r.opts) != 0 {
			t.Errorf("%s: notice %q starts %d", why, r.h.notice, len(r.opts))
		}
	}
}

func TestAGrokBuildAgentWithoutASessionOfArborsIsNotBranched(t *testing.T) {
	r := gkBranchRig(t)
	r.parent.ResumeID = ""
	if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil || !strings.Contains(r.h.notice, "an older Arbor started it") {
		t.Errorf("notice %q", r.h.notice)
	}
}
