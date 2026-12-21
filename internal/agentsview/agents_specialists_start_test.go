package agentsview

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// An approved specialist is told it is one from its first start, although the
// project lists it only once the start worked.
func TestFirstStartOfAnApprovedSpecialistGetsTheSpecialistLines(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	opts := tmuxdesk.StartOptions{Name: "lit", Dir: r.alpha.Path}
	r.run(t, r.s.startAgentAs(opts, r.alpha.ID, "", false, "", true))
	text := readText(t, r.opts[len(r.opts)-1].PromptFile)
	if !strings.Contains(text, "You are a specialist in") || strings.Contains(text, "kept by the project lead") {
		t.Errorf("first start text %q", text)
	}
	// Nothing was marked by the start itself: the mark is written after it.
	if p, _, _ := r.h.ws.ProjectByID(r.alpha.ID); p.IsSpecialist("lit") {
		t.Error("the start marked the agent before the outcome was recorded")
	}
	// An ordinary start of the same name still gets the reader's line.
	r.run(t, r.s.startAgentWith(opts, r.alpha.ID, "", false, ""))
	if text := readText(t, r.opts[len(r.opts)-1].PromptFile); strings.Contains(text, "You are a specialist in") {
		t.Errorf("an ordinary start got the specialist lines: %q", text)
	}
	// A later start reads the mark, as before.
	if err := r.h.ws.AddSpecialist(r.alpha.ID, "lit"); err != nil {
		t.Fatal(err)
	}
	r.run(t, r.s.startAgentWith(opts, r.alpha.ID, "", false, ""))
	if text := readText(t, r.opts[len(r.opts)-1].PromptFile); !strings.Contains(text, "You are a specialist in") {
		t.Errorf("a later start lost the specialist lines: %q", text)
	}
}

// A specialist start that fails leaves no specialist mark behind, through the
// real path: the failed AgentStartedMsg reaches the handler that records the
// outcome, and the request is waiting again.
func TestAFailedSpecialistStartLeavesNoMark(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	ws := r.h.ws
	if err := ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ws.RolesDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePath("literature.md"), []byte("---\nname: Literature\nkind: agent\nbackend: claudecode\n---\nYou read papers.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	req, err := ws.AskSpecialist(workspace.SpecialistAsk{ProjectID: r.alpha.ID, Lead: "boss", Craft: "Literature", Name: "lit", Why: "x"}, now)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := ws.SnapshotRequest(req.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ws.BeginApprove(req.ID, snap.Hash, now, func(string) (bool, error) { return false, nil }, ownsAll)
	if err != nil {
		t.Fatal(err)
	}
	r.failAt = true
	opts := tmuxdesk.StartOptions{Name: "lit", Dir: r.alpha.Path}
	msg, ok := r.s.startAgentAs(opts, r.alpha.ID, "", false, "", true)().(AgentStartedMsg)
	if !ok || msg.Err == nil {
		t.Fatalf("the start did not fail: %+v", msg)
	}
	msg.SpecialistRequest, msg.SpecialistAttempt = req.ID, res.Attempt
	finish := r.s.HandleAgentStarted(msg) // the failed start reaches the handler of the outcome
	if finish == nil {
		t.Fatal("the handler wrote no outcome")
	}
	r.run(t, finish)
	if p, _, _ := ws.ProjectByID(r.alpha.ID); p.IsSpecialist("lit") || len(p.Specialists) != 0 {
		t.Errorf("a failed start left a mark: %+v", p.Specialists)
	}
	got, _, _ := ws.ReadRequest(req.ID)
	if got.StatusLine(time.Now()) != "waiting" {
		t.Errorf("the request after a failed start: %q", got.StatusLine(time.Now()))
	}
}
