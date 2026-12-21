package agentops

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// askedRig is a fold rig whose parent has uncommitted work, so the fold fell
// back to asking the parent; y was pressed on that offer.
func askedRig(t *testing.T) *foldRig {
	t.Helper()
	r := newFoldRig(t, false)
	write(t, filepath.Join(r.pwt, "wip.txt"), "parent's own work\n")
	r.open(t)
	r.press(t, "y")
	return r
}

// parentMerges is the parent doing what it was asked: commit its own work,
// then merge the child's branch.
func parentMerges(t *testing.T, r *foldRig) {
	t.Helper()
	git(t, r.pwt, "add", "-A")
	git(t, r.pwt, "commit", "-q", "-m", "parent work")
	git(t, r.pwt, "merge", "-q", "--no-ff", "-m", "merge child", "arbor/child")
}

// look runs the poll-time check and hands its answer to the State.
func look(t *testing.T, r *foldRig) {
	t.Helper()
	cmd := r.st.CheckFoldMerges()
	if cmd == nil {
		t.Fatal("no check was started for an agent that is waiting for a merge")
	}
	msg, ok := cmd().(foldWatchMsg)
	if !ok {
		t.Fatal("the check did not answer with a foldWatchMsg")
	}
	r.st.handleFoldWatch(msg)
}

func TestFoldPaneSaysWhyTheDirectMergeWasRefused(t *testing.T) {
	r := newFoldRig(t, false)
	write(t, filepath.Join(r.pwt, "wip.txt"), "x\n")
	r.open(t)
	view := r.st.AgentFoldView()
	if !strings.Contains(view, "Because parent's worktree has uncommitted changes") ||
		!strings.Contains(r.st.foldKeysHint(), "can't merge directly: parent's worktree has uncommitted changes") {
		t.Errorf("dirty parent: pane\n%s\nhint %q", view, r.st.foldKeysHint())
	}
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "because parent's worktree has uncommitted changes") {
		t.Errorf("notice after the ask = %q", r.h.notice)
	}

	c := newFoldRig(t, false)
	write(t, filepath.Join(c.pwt, "a.txt"), "parent says two\n")
	git(t, c.pwt, "commit", "-q", "-am", "parent edit")
	write(t, filepath.Join(c.cwt, "a.txt"), "child says three\n")
	c.open(t)
	if !strings.Contains(c.st.AgentFoldView(), "Because the merge would conflict") {
		t.Errorf("conflict: pane\n%s", c.st.AgentFoldView())
	}
}

func TestMergeAskedIsSavedAndReloaded(t *testing.T) {
	r := askedRig(t)
	n := r.h.tree.Get(r.child.ID)
	if n.MergeAsked == "" || n.MergeAsked != git(t, r.repo, "rev-parse", "arbor/child") ||
		n.MergeAskSummary != foldSummaryText || n.MergedByParent {
		t.Fatalf("node: asked %q summary %q merged %v", n.MergeAsked, n.MergeAskSummary, n.MergedByParent)
	}
	if r.h.saves == 0 {
		t.Error("the mark was not saved")
	}
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, r.h.tree.State()); err != nil {
		t.Fatal(err)
	}
	st, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	back := st.Nodes[r.child.ID]
	if back == nil || back.MergeAsked != n.MergeAsked || back.MergeAskSummary != foldSummaryText || back.MergedByParent {
		t.Fatalf("reloaded node: %+v", back)
	}
}

func TestFoldWatchDetectsTheParentsMerge(t *testing.T) {
	r := askedRig(t)
	look(t, r)
	if r.h.tree.Get(r.child.ID).MergedByParent {
		t.Fatal("marked merged before the parent merged anything")
	}
	parentMerges(t, r)
	look(t, r)
	n := r.h.tree.Get(r.child.ID)
	if !n.MergedByParent {
		t.Fatal("the parent's merge was not noticed")
	}
	if !strings.Contains(r.h.notice, "merged by its parent") {
		t.Errorf("notice = %q", r.h.notice)
	}
	// The parent branch moving on does not change the answer.
	write(t, filepath.Join(r.pwt, "later.txt"), "more\n")
	git(t, r.pwt, "add", "-A")
	git(t, r.pwt, "commit", "-q", "-m", "later")
	look(t, r)
	if !r.h.tree.Get(r.child.ID).MergedByParent {
		t.Error("lost the merged mark after the parent moved on")
	}
	// A node nobody asked about is not looked at.
	r.h.tree.Get(r.child.ID).MergeAsked = ""
	if r.st.CheckFoldMerges() != nil {
		t.Error("checked an agent that was not waiting for a merge")
	}
}

func TestFinishOfAnUnmergedBranchRefusesAndChangesNothing(t *testing.T) {
	r := askedRig(t)
	// The mark says merged, but the parent has not merged it (a stale mark).
	r.h.tree.Get(r.child.ID).MergedByParent = true
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if !r.st.AgentFoldOpen() || !r.st.fold.Finish || !strings.Contains(r.st.AgentFoldView(), "Finish the fold") {
		t.Fatalf("no finish pane; notice %q", r.h.notice)
	}
	r.press(t, "y")
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "not merged") {
		t.Errorf("pane open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	if len(r.h.stopCalls) != 0 || !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("something was stopped or removed for an unmerged branch")
	}
	n := r.h.tree.Get(r.child.ID)
	if n.Status == tree.StatusFolded || n.MergedByParent || n.MergeAsked == "" {
		t.Errorf("node after the refusal: %+v", n)
	}
}

func TestFinishRefusesAFolderWithUncommittedWork(t *testing.T) {
	r := askedRig(t)
	parentMerges(t, r)
	look(t, r)
	write(t, filepath.Join(r.cwt, "new.txt"), "work the child did after the merge\n")
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	r.press(t, "y")
	if len(r.h.stopCalls) != 0 || !exists(filepath.Join(r.cwt, "new.txt")) || !branchExists(t, r.repo, "arbor/child") ||
		!strings.Contains(r.h.notice, "uncommitted") {
		t.Errorf("stops %v notice %q", r.h.stopCalls, r.h.notice)
	}
}

func openFinish(t *testing.T, r *foldRig) {
	t.Helper()
	parentMerges(t, r)
	look(t, r)
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if !r.st.AgentFoldOpen() || !r.st.fold.Finish {
		t.Fatalf("no finish pane; notice %q", r.h.notice)
	}
	if !strings.Contains(r.st.foldKeysHint(), "and remove") || len(r.h.stopCalls) != 0 {
		t.Errorf("hint %q, stops before y: %v", r.st.foldKeysHint(), r.h.stopCalls)
	}
}

func TestFinishWithTheIdentityRefusedStopsNothingAndLeavesTheFolder(t *testing.T) {
	r := askedRig(t)
	r.h.stopErr = errors.New("that is not the agent Arbor started: another agent has the name")
	openFinish(t, r)
	r.press(t, "y")
	if !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("the folder or branch was removed although the agent could not be confirmed")
	}
	if len(r.h.paneAsks) != 0 {
		t.Error("asked about panes although nothing was stopped")
	}
	n := r.h.tree.Get(r.child.ID)
	if n.Status == tree.StatusFolded || n.WorktreePath != r.cwt || !strings.Contains(r.h.notice, "not stopped") {
		t.Errorf("status %s path %q notice %q", n.Status, n.WorktreePath, r.h.notice)
	}
}

func TestFinishKeepsAFolderAPaneIsStillIn(t *testing.T) {
	r := askedRig(t)
	r.h.panesIn = []string{"shell:%9"}
	openFinish(t, r)
	r.press(t, "y")
	if len(r.h.stopCalls) != 1 || len(r.h.paneAsks) != 1 {
		t.Errorf("stops %v pane asks %v", r.h.stopCalls, r.h.paneAsks)
	}
	if !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("the folder or branch was removed although a pane is still in it")
	}
	if !strings.Contains(r.h.notice, "shell:%9 is still in it") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestFinishNCancelsWithNothingChanged(t *testing.T) {
	r := askedRig(t)
	openFinish(t, r)
	r.press(t, "n")
	if r.st.AgentFoldOpen() || len(r.h.stopCalls) != 0 || !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("n changed something")
	}
	if n := r.h.tree.Get(r.child.ID); n.Status == tree.StatusFolded || !n.MergedByParent {
		t.Errorf("node: %+v", n)
	}
}

func TestFinishSuccessStopsRemovesAndFolds(t *testing.T) {
	r := askedRig(t)
	openFinish(t, r)
	parentHead := git(t, r.pwt, "rev-parse", "HEAD")
	r.press(t, "y")
	if len(r.h.stopCalls) != 1 || r.h.stopCalls[0] != "add-b %5 4242" {
		t.Errorf("stop calls %v", r.h.stopCalls)
	}
	if exists(r.cwt) || branchExists(t, r.repo, "arbor/child") {
		t.Error("the folder or branch is still there")
	}
	if git(t, r.pwt, "rev-parse", "HEAD") != parentHead {
		t.Error("finishing touched the parent's branch")
	}
	n := r.h.tree.Get(r.child.ID)
	if n.Status != tree.StatusFolded || n.WorktreePath != "" || n.Summary != foldSummaryText ||
		n.MergeAsked != "" || n.MergeAskSummary != "" || n.MergedByParent {
		t.Errorf("node after finishing: %+v", n)
	}
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "merged by parent") {
		t.Errorf("pane open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}

func TestFoldOfARestartStoppedAgentLeavesNoRestartRow(t *testing.T) {
	r := newFoldRig(t, false)
	r.child.ResumeID, r.child.StoppedByRestart = "sess-C1", true
	r.open(t)
	r.press(t, "y")
	n := r.h.tree.Get(r.child.ID)
	if n.Status != tree.StatusFolded || n.StoppedByRestart || !n.EndedByYou {
		t.Errorf("node after the fold: %+v", n)
	}
	if got := r.st.RestoreNodes(); len(got) != 0 {
		t.Errorf("R still offers %d folded agents", len(got))
	}
}

func TestFinishOfARestartStoppedAgentLeavesNoRestartRow(t *testing.T) {
	r := askedRig(t)
	r.child.ResumeID, r.child.StoppedByRestart = "sess-C1", true
	openFinish(t, r)
	r.press(t, "y")
	if n := r.h.tree.Get(r.child.ID); n.Status != tree.StatusFolded || n.StoppedByRestart {
		t.Errorf("node after finishing: %+v", n)
	}
}

func TestFinishRefusesATamperedBranchOrPath(t *testing.T) {
	r := askedRig(t)
	parentMerges(t, r)
	look(t, r)
	n := r.h.tree.Get(r.child.ID)
	n.WorktreeBranch = "main"
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "not an Arbor branch") {
		t.Errorf("pane open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	n.WorktreeBranch = "arbor/child"
	n.WorktreePath = r.repo
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || len(r.h.stopCalls) != 0 || !exists(r.cwt) {
		t.Errorf("pane open %v stops %v", r.st.AgentFoldOpen(), r.h.stopCalls)
	}
}
