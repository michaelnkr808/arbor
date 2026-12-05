package agentops

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// The fixes after the safety review of adopting outside sessions.

func TestClaudeContinueInTheSamePaneIsANewNodeAndTheOldOneEnds(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	old := outsideNodes(h)[0]
	// the owner quit Claude and ran `claude --continue`: the same conversation, another process
	polled(h, outsideEntry("sid-1", 5000, startB, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	if old.Process.ClaudePID == 5000 || old.Process.ClaudeStart == startB {
		t.Fatalf("the old node was re-pointed at the new process: %+v", old)
	}
	if old.Outside || old.Process.ClaudePID != 0 || old.ResumeID != "" {
		t.Errorf("the old node must end with no process and no resume id: %+v", old)
	}
	nodes := outsideNodes(h)
	if len(nodes) != 1 || nodes[0] == old || nodes[0].Process.ClaudePID != 5000 || nodes[0].Process.ClaudeStart != startB {
		t.Fatalf("outside nodes = %+v, want one new node for pid 5000", nodes)
	}
	// and it stays that way
	st.SyncClaudeNodes(time.Now())
	if len(outsideNodes(h)) != 1 || outsideNodes(h)[0].Process.ClaudePID != 5000 {
		t.Error("the next poll changed it")
	}
}

func TestAPollBetweenWAndYNeverMakesYSignalAnotherProcess(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.PauseOrResume()) // the question is about pid 4242
	if !st.StopPending() {
		t.Fatalf("no question: %q", h.notice)
	}
	// meanwhile the owner ran `claude --continue`: another process, same conversation
	polled(h, outsideEntry("sid-1", 5000, startB, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	drain(t, st, st.StopKey(keyOf("y")))
	if len(h.outsideStops) != 0 {
		t.Fatalf("y signalled %v, but the question was about pid 4242 and it is gone", h.outsideStops)
	}
	if !strings.Contains(h.notice, "Not stopped") {
		t.Errorf("notice = %q", h.notice)
	}
	_ = node
	// and a node that is somehow re-pointed between w and y is refused too
	st2, h2, node2 := adopted(t)
	drain(t, st2, st2.PauseOrResume())
	node2.Process.ClaudePID, node2.Process.ClaudeStart = 5000, startB
	drain(t, st2, st2.StopKey(keyOf("y")))
	if len(h2.outsideStops) != 0 || !strings.Contains(h2.notice, "different process") {
		t.Errorf("stops %v notice %q", h2.outsideStops, h2.notice)
	}
}

func TestWRefusesWhenTwoLiveSessionsShareTheConversation(t *testing.T) {
	st, h, _ := adopted(t)
	h.outsideStopRefusal = "Two running sessions are in that conversation; end one of them first"
	drain(t, st, st.PauseOrResume())
	if st.StopPending() || h.notice != h.outsideStopRefusal || len(h.outsideStops) != 0 {
		t.Errorf("pending %v notice %q", st.StopPending(), h.notice)
	}
}

func TestANodeUnmarkedAsADuplicateKeepsNoResumeIdOfALiveProcess(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	first := outsideNodes(h)[0]
	dup, _ := h.tree.AddAgentNode(tree.RootID, "copy", tree.NodeAgent, "claude:term-other")
	dup.ClaudeID, dup.Outside, dup.Process.ClaudePID, dup.Process.ClaudeStart, dup.AgentRuntime = "term-other", true, 4242, startA, tree.RuntimeClaude
	dup.ResumeID, dup.ClaudeCwd, dup.Kept = "sid-1", "/work/repo", true // kept, so it ends instead of going away
	st.SyncClaudeNodes(time.Now())
	if got := h.tree.Get(dup.ID); got == nil || got.Outside || got.ResumeID != "" || resumable(got) {
		t.Fatalf("the duplicate = %+v: it must not be resumable while its process is live", got)
	}
	if !first.Outside {
		t.Error("the node the poll lists lost its mark")
	}
}

func TestAnAgentArborStartedKeepsItsRecordAndIsNeverMarkedOutside(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	e := lead("S1", "mine", "idle")
	e.StartedHere, e.StartedPane, e.StartedPID = true, "%9", 31337
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	n := nodeWithKey(t, h, "claude:S1")
	if n.Process.TmuxSession != "mine" || n.Process.TmuxPane != "%9" || n.Process.TmuxPID != 31337 || !n.Kept {
		t.Fatalf("the record of the agent Arbor started = %+v", n)
	}
	// after a restart the same session is listed with a live card and no "started here" memory
	o := outsideEntry("S1", 4242, startA, "/work/repo", "idle")
	o.Key, o.ID = "claude:S1", "S1"
	polled(h, o)
	st.SyncClaudeNodes(time.Now())
	if n.Outside {
		t.Error("an agent Arbor started became outside after a restart")
	}
}

// ---- folding a branch into an adopted parent ----

func outsideParentRig(t *testing.T, dir string) *foldRig {
	t.Helper()
	r := newFoldRigMode(t, rigProjectParent)
	r.parent.Outside, r.parent.Process.ClaudePID, r.parent.Process.ClaudeStart, r.parent.ClaudeCwd = true, 4242, startA, dir
	return r
}

func TestFoldIntoAnAdoptedParentInTheProjectFolderKeepsEveryGuard(t *testing.T) {
	r := outsideParentRig(t, "") // ClaudeCwd set below: the project folder
	r.parent.ClaudeCwd = r.repo
	mainBefore := git(t, r.repo, "rev-parse", "main")
	// at rest is needed at u...
	r.parent.ClaudeState = "working"
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || r.h.notice != "The parent is busy; fold when it stops" {
		t.Fatalf("busy at u: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	// ...the question names the folder and the branch...
	r.parent.ClaudeState = "idle"
	r.open(t)
	if q := "Merge arbor/child into main in " + homeShort(r.repo) + "? y/n"; !strings.Contains(r.st.AgentFoldView(), q) {
		t.Fatalf("pane lacks %q:\n%s", q, r.st.AgentFoldView())
	}
	// ...and again right before the merge
	r.parent.ClaudeState = "working"
	r.press(t, "y")
	if git(t, r.repo, "rev-parse", "main") != mainBefore || len(r.h.sends) != 0 || !strings.Contains(r.h.notice, "nothing was merged") {
		t.Fatalf("busy at y: notice %q", r.h.notice)
	}
	// at rest: it merges, shows the undo line, and the summary goes only through the answer path
	r.parent.ClaudeState = "idle"
	r.press(t, "y")
	if git(t, r.repo, "show", "main:b.txt") != "hello" {
		t.Fatal("the merge did not land")
	}
	if !strings.Contains(r.h.notice, "undo: git reset --merge "+mainBefore) {
		t.Errorf("no undo line: %q", r.h.notice)
	}
	if len(r.h.sends) != 1 || r.h.sends[0].Key != "claude:P1" {
		t.Errorf("sends = %+v (the summary may only be typed through SendToAgent)", r.h.sends)
	}
}

func TestFoldIntoAnAdoptedParentInAnotherWorktreeLandsInThatWorktree(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	wt := filepath.Join(t.TempDir(), "side")
	git(t, r.repo, "worktree", "add", "-q", "-b", "feat/side", wt)
	if out, err := exec.Command("git", "-C", wt, "rev-parse", "--show-toplevel").Output(); err == nil {
		wt = strings.TrimSpace(string(out))
	}
	r.parent.Outside, r.parent.Process.ClaudePID, r.parent.Process.ClaudeStart, r.parent.ClaudeCwd = true, 4242, startA, filepath.Join(wt, "sub")
	r.child.BaseBranch = "feat/side" // what the branch from that worktree recorded
	mainBefore := git(t, r.repo, "rev-parse", "main")
	r.open(t)
	view := r.st.AgentFoldView()
	if !strings.Contains(view, "Merge arbor/child into feat/side in "+homeShort(wt)+"? y/n") {
		t.Fatalf("the question must name the other worktree and its branch:\n%s", view)
	}
	r.press(t, "y")
	if git(t, wt, "show", "feat/side:b.txt") != "hello" {
		t.Fatalf("the merge did not land in the worktree; notice %q", r.h.notice)
	}
	if git(t, r.repo, "rev-parse", "main") != mainBefore {
		t.Error("main, the project folder's branch, was touched")
	}
	if !strings.Contains(r.h.notice, "undo: git reset --merge") {
		t.Errorf("no undo line: %q", r.h.notice)
	}
}
