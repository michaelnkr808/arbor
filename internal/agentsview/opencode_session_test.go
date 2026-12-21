package agentsview

import (
	"context"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const ocNamed = "ses_0mNAf4wUvYcnSABl0QWj1jFsIh"

func TestThePickerStartsANewOpenCodeAgentInASessionArborNamedAndKeepsIt(t *testing.T) {
	openCodeOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	r.run(t, r.s.startAgent(openCodeChoice(), "oc"))
	if len(r.opts) != 1 {
		t.Fatalf("starts %+v, notice %q", r.opts, r.h.notice)
	}
	id := r.opts[0].SessionID
	if !tmuxdesk.OpenCodeSessionID(id) || r.opts[0].Resume != "" {
		t.Fatalf("options %+v", r.opts[0])
	}
	if st := r.s.agents.Started["oc"]; st.Conv != id {
		t.Errorf("started %+v, want session %s", st, id)
	}
}

func TestAnOpenCodeAgentInAWorktreeIsRecordedWithTheSessionArborNamed(t *testing.T) {
	openCodeOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	r.run(t, r.s.startAgentInWorktree(&wherePlan{Choice: openCodeChoice(), Name: "oc", Base: "main"}))
	if len(r.opts) != 1 || !tmuxdesk.OpenCodeSessionID(r.opts[0].SessionID) {
		t.Fatalf("starts %+v, notice %q", r.opts, r.h.notice)
	}
	var n *tree.Node
	for _, x := range r.h.tree.State().Nodes {
		if x.Process.TmuxSession == "oc" {
			n = x
		}
	}
	if n == nil || n.ResumeID != r.opts[0].SessionID {
		t.Fatalf("record %+v, want session %s", n, r.opts[0].SessionID)
	}
}

func TestAnOpenCodeResumeContinuesTheSessionArborNamedWithItsModel(t *testing.T) {
	r, calls := resumeRig(t)
	openCodeOnPath(t, true)
	n, err := r.h.tree.AddAgentNode(tree.RootID, "oc", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime, n.Process.TmuxSession = "oc", true, "opencode", "oc"
	n.AgentModel = "opencode/big-pickle"
	r.s.syncRoles()
	if _, err := r.s.ResumeAgent(context.Background(), "opencode", ocNamed, r.alpha.Path, "oc", false); err != nil {
		t.Fatal(err)
	}
	o := (*calls)[0]
	if o.Program != tmuxdesk.ProgramOpenCode || o.Resume != ocNamed || o.SessionID != "" || o.Dir != r.alpha.Path || o.Model != "opencode/big-pickle" || o.Effort != "" || len(o.Args) != 0 {
		t.Errorf("options %+v", o)
	}
	if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: "opencode", ID: ocNamed, Dir: r.alpha.Path, Name: "oc", Model: "opencode/big-pickle"}); err != nil {
		t.Fatal(err)
	}
	if o := (*calls)[1]; o.Program != tmuxdesk.ProgramOpenCode || o.Resume != ocNamed || o.Model != "opencode/big-pickle" {
		t.Errorf("restore options %+v", o)
	}
}

func TestAnOpenCodeResumeRefusesASessionArborDidNotName(t *testing.T) {
	r, calls := resumeRig(t)
	openCodeOnPath(t, true)
	for _, id := range []string{"", "conv-a", "0123abcd-0123-4abc-8abc-0123456789ab"} {
		if _, err := r.s.ResumeAgent(context.Background(), "opencode", id, r.alpha.Path, "oc", false); err == nil || !strings.Contains(err.Error(), "will not guess") {
			t.Errorf("%q: %v", id, err)
		}
		if _, err := r.s.RestoreAgent(context.Background(), RestoreSpec{Runtime: "opencode", ID: id, Dir: r.alpha.Path, Name: "oc"}); err == nil || !strings.Contains(err.Error(), "will not guess") {
			t.Errorf("restore %q: %v", id, err)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("started %+v", *calls)
	}
}

func TestAClosedOpenCodeAgentStartsAgainInTheNewSessionItWasGiven(t *testing.T) {
	r, calls := resumeRig(t)
	openCodeOnPath(t, true)
	if _, err := r.s.StartOpenCodeFresh(context.Background(), r.alpha.Path, "oc", "conv-a"); err == nil || len(*calls) != 0 {
		t.Fatalf("a made-up id: %v, starts %+v", err, *calls)
	}
	st, err := r.s.StartOpenCodeFresh(context.Background(), r.alpha.Path, "oc", ocNamed)
	if err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("starts %+v", *calls)
	}
	if o := (*calls)[0]; o.Program != tmuxdesk.ProgramOpenCode || o.SessionID != ocNamed || o.Resume != "" || o.Dir != r.alpha.Path {
		t.Errorf("options %+v", o)
	}
	if st.SessionID != ocNamed {
		t.Errorf("started %+v", st)
	}
}

func TestTheBottomLineCountsAnOpenCodeRecordOnlyInASessionArborNamed(t *testing.T) {
	openCodeOnPath(t, true)
	s, h, _, _ := newState(t)
	o, _ := h.tree.AddAgentNode(tree.RootID, "keen-cedar", tree.NodeAgent, "")
	o.StoppedByRestart, o.AgentRuntime, o.ResumeID = true, "opencode", "conv-a"
	if got := s.RestoreNote(); got != "" {
		t.Errorf("a session Arbor did not name: note = %q", got)
	}
	o.ResumeID = ocNamed
	if got := s.RestoreNote(); got != "1 agent stopped by a restart · R restores it" {
		t.Errorf("its named session: note = %q", got)
	}
}
