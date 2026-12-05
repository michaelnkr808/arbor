package agentops

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFinishPaneListsTheIgnoredFilesRemovalDeletes(t *testing.T) {
	r := askedRig(t)
	openFinish(t, r)
	if v := r.st.AgentFoldView(); !strings.Contains(v, "deletes these ignored files: debug.log") {
		t.Errorf("pane:\n%s", v)
	}
}

// Finishing needs a project-folder parent at rest, like a fold, at u and
// again right before y.
func TestFinishNeedsAProjectFolderParentAtRest(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	write(t, filepath.Join(r.repo, "wip.txt"), "parent's own work\n")
	r.open(t)
	r.press(t, "y") // asked
	git(t, r.repo, "add", "-A")
	git(t, r.repo, "commit", "-q", "-m", "parent work")
	git(t, r.repo, "merge", "-q", "--no-ff", "-m", "merge child", "arbor/child")
	look(t, r)
	if !r.h.tree.Get(r.child.ID).MergedByParent {
		t.Fatal("the merge was not noticed")
	}
	r.parent.ClaudeState = "working"
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "busy") {
		t.Fatalf("busy at u: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	r.parent.ClaudeState = "idle"
	startFoldAnswered(t, r.st)
	if !r.st.AgentFoldOpen() || !r.st.fold.Finish {
		t.Fatalf("no finish pane; notice %q", r.h.notice)
	}
	r.parent.ClaudeState = "working"
	r.press(t, "y")
	if r.st.AgentFoldOpen() || len(r.h.stopCalls) != 0 || !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") ||
		!strings.Contains(r.h.notice, "busy") {
		t.Fatalf("busy at y: stops %v notice %q", r.h.stopCalls, r.h.notice)
	}
}

func TestAnOlderLookNeverOverwritesANewerOne(t *testing.T) {
	r := askedRig(t)
	parentMerges(t, r)
	oldCmd := r.st.CheckFoldMerges() // started first
	newCmd := r.st.CheckFoldMerges()
	oldMsg, newMsg := oldCmd().(foldWatchMsg), newCmd().(foldWatchMsg)
	if oldMsg.Seq >= newMsg.Seq {
		t.Fatalf("seq %d then %d", oldMsg.Seq, newMsg.Seq)
	}
	r.st.handleFoldWatch(newMsg) // the newer answer arrives first: merged
	r.st.handleFoldWatch(foldWatchMsg{Seq: oldMsg.Seq, Merged: map[string]bool{r.child.ID: false}})
	if !r.h.tree.Get(r.child.ID).MergedByParent {
		t.Fatal("a stale answer undid the newer one")
	}
}

func TestATopLevelNodeIsNeverFinishable(t *testing.T) {
	r := newFoldRig(t, true)
	n := r.h.tree.Get(r.child.ID)
	n.MergeAsked, n.MergedByParent = "abc", true // as if hand-edited
	if r.st.CheckFoldMerges() != nil {
		t.Error("a top-level node was watched")
	}
	r.st.handleFoldWatch(foldWatchMsg{Seq: 1 << 40, Merged: map[string]bool{n.ID: true}})
	if cmd := r.st.startFinish(n); cmd != nil || r.st.AgentFoldOpen() {
		t.Error("startFinish accepted a top-level node")
	}
	r.h.cursor = n.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() && r.st.fold.Finish {
		t.Fatal("a finish pane opened for a top-level node")
	}
}
