package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func ocBranchRig(t *testing.T) *branchRig {
	t.Helper()
	openCodeOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	p, err := r.h.tree.AddAgentNode(tree.RootID, "oc1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	p.Kept, p.BaseBranch, p.AgentRuntime, p.ClaudeID, p.ResumeID = true, "main", "opencode", "oc1", ocNamed
	p.Process.TmuxSession, p.AgentModel = "oc1", "opencode/big-pickle"
	r.s.agents.OpenCodePanes = []CodexPane{{Name: "oc1", Path: r.alpha.Path, PaneID: "%2", Runtime: "opencode"}}
	r.parent = p
	return r
}

func TestAnOpenCodeAgentBranchesIntoANewSessionOfArborsOnItsModel(t *testing.T) {
	r := ocBranchRig(t)
	r.branch(t, "try the other way")
	if got := strings.Join(r.g.calls, ","); got != "snapshot,slug,worktree:snap123,start,started" {
		t.Fatalf("order = %q, notice %q", got, r.h.notice)
	}
	o := r.opts[0]
	if o.Program != tmuxdesk.ProgramOpenCode || o.Fork == nil || o.Fork.From != ocNamed || o.Fork.Instruction != "try the other way" {
		t.Fatalf("opts = %+v", o)
	}
	if !tmuxdesk.OpenCodeSessionID(o.SessionID) || o.SessionID == ocNamed || o.Resume != "" {
		t.Errorf("the copy's session %q", o.SessionID)
	}
	if o.Model != "opencode/big-pickle" || !strings.HasPrefix(o.Dir, "/home/worktrees/p1/") || o.PromptFile != "" {
		t.Errorf("opts = %+v", o)
	}
	kids := r.h.tree.Children(r.parent.ID)
	if len(kids) != 1 {
		t.Fatalf("children = %d", len(kids))
	}
	k := kids[0]
	if k.AgentRuntime != "opencode" || k.BranchKind != tree.BranchAgent || k.ResumeID != o.SessionID || k.Process.TmuxSession != o.Name {
		t.Errorf("child = %+v", k)
	}
	if st := r.s.agents.Started[o.Name]; st.Conv != o.SessionID || st.Model != "opencode/big-pickle" || st.Program != tmuxdesk.ProgramOpenCode {
		t.Errorf("started %+v", st)
	}
	if r.parent.ResumeID != ocNamed || len(r.h.tree.Children(r.parent.ID)) != 1 {
		t.Errorf("the parent's record changed: %+v", r.parent)
	}
}

func TestAnOpenCodeBranchKeepsItsParentsIdentity(t *testing.T) {
	r := ocBranchRig(t)
	prompt := filepath.Join(t.TempDir(), "ox.md")
	if err := os.WriteFile(prompt, []byte("You are Ox.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.parent.AgentRole = "Ox"
	r.h.resolved = tmuxdesk.StartOptions{Program: "opencode", PromptFile: prompt}
	r.branch(t, "try the other way")
	if len(r.opts) != 1 {
		t.Fatalf("starts %+v, notice %q", r.opts, r.h.notice)
	}
	o := r.opts[0]
	if o.PromptFile == "" || !strings.HasPrefix(readText(t, o.PromptFile), "You are Ox.") || o.Model != "opencode/big-pickle" {
		t.Errorf("opts = %+v", o)
	}
	if st := r.s.agents.Started[o.Name]; st.Role != "Ox" {
		t.Errorf("started %+v", st)
	}
}

func TestAnOpenCodeAgentWithoutASessionOfArborsIsNotBranched(t *testing.T) {
	unnamed := "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"
	for name, c := range map[string]struct {
		set  func(r *branchRig)
		want string
	}{
		"no session":           {func(r *branchRig) { r.parent.ResumeID = "" }, unnamed},
		"not Arbor's":          {func(r *branchRig) { r.parent.ResumeID = "conv-a" }, unnamed},
		"not Arbor's, no path": {func(r *branchRig) { r.parent.ResumeID = "conv-a"; openCodeOnPath(t, false) }, unnamed},
		"no pane":              {func(r *branchRig) { r.s.agents.OpenCodePanes = nil }, "Arbor can't find that agent's conversation yet, so it can't be branched"},
	} {
		r := ocBranchRig(t)
		c.set(r)
		if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil || r.s.agents.Prompt.branch != nil {
			t.Errorf("%s: a branch question opened", name)
		}
		if r.h.notice != c.want || len(r.opts) != 0 {
			t.Errorf("%s: notice %q starts %d", name, r.h.notice, len(r.opts))
		}
	}
}
