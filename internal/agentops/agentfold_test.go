package agentops

import (
	tea "github.com/charmbracelet/bubbletea"

	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// foldRig is a real git repository (the project folder, on main) with Arbor
// worktrees under a temp home: a parent agent on arbor/parent and a child agent
// branched from it on arbor/child. The model is a scripted fake.
type foldRig struct {
	st     *State
	h      *fakeHost
	fake   *testkit.FakeProvider
	repo   string
	home   string
	parent *tree.Node
	child  *tree.Node
	pwt    string // the parent's worktree
	cwt    string // the child's worktree
}

const foldSummaryText = "I added b.txt with the greeting the parent asked for."

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-C", dir}, args...)...)
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newFoldRig builds the repo and the two agents. topLevel makes the child a
// top-level worktree agent (no parent agent) branched from main.
func newFoldRig(t *testing.T, topLevel bool) *foldRig {
	t.Helper()
	if topLevel {
		return newFoldRigMode(t, rigTopLevel)
	}
	return newFoldRigMode(t, rigWorktreeParent)
}

// The shapes of a fold rig.
const (
	rigWorktreeParent = iota // the parent works in its own arbor worktree
	rigTopLevel              // no parent agent: a top-level worktree agent
	rigProjectParent         // the parent agent works in the project folder itself
)

func newFoldRigMode(t *testing.T, mode int) *foldRig {
	t.Helper()
	topLevel := mode == rigTopLevel
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	fake := newFakeProvider(foldSummaryText)
	st, h := newState(t, fake)
	r := &foldRig{st: st, h: h, fake: fake, repo: t.TempDir(), home: t.TempDir()}
	h.ws = workspace.Open(r.home)
	h.provider = keys.ClaudeCode
	h.projectPath = r.repo
	git(t, r.repo, "init", "-q", "-b", "main")
	write(t, filepath.Join(r.repo, "a.txt"), "one\n")
	write(t, filepath.Join(r.repo, ".gitignore"), "*.log\n")
	git(t, r.repo, "add", "-A")
	git(t, r.repo, "commit", "-q", "-m", "start")

	g, err := gitwork.New(r.home)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tr := h.tree
	parentID := tree.RootID
	from := "main"
	if mode == rigProjectParent {
		p, _ := tr.AddAgentNode(tree.RootID, "parent", tree.NodeAgent, "")
		p.ClaudeID, p.ClaudeName, p.Kept, p.AgentRuntime, p.ClaudeState = "P1", "parent", true, tree.RuntimeClaude, "idle"
		r.parent, parentID, r.pwt = p, p.ID, r.repo
	}
	if mode == rigWorktreeParent {
		pwt, pbr, err := g.CreateWorktree(ctx, r.repo, "p1", "parent", "main")
		if err != nil {
			t.Fatal(err)
		}
		r.pwt = pwt
		p, _ := tr.AddAgentNode(tree.RootID, "parent", tree.NodeAgent, "")
		p.ClaudeID, p.ClaudeName, p.Kept, p.AgentRuntime = "P1", "parent", true, tree.RuntimeClaude
		p.WorktreePath, p.WorktreeBranch, p.BaseBranch, p.ForkPoint = pwt, pbr, "main", git(t, r.repo, "rev-parse", "main")
		r.parent, parentID = p, p.ID
		from = git(t, pwt, "rev-parse", "HEAD")
	}
	cwt, cbr, err := g.CreateWorktree(ctx, r.repo, "p1", "child", from)
	if err != nil {
		t.Fatal(err)
	}
	r.cwt = cwt
	c, _ := tr.AddAgentNode(parentID, "branch: add b", tree.NodeAgent, "")
	c.ClaudeID, c.ClaudeName, c.Kept, c.AgentRuntime = "C1", "branch: add b", true, tree.RuntimeClaude
	c.WorktreePath, c.WorktreeBranch, c.BaseBranch, c.ForkPoint = cwt, cbr, "main", from
	// The record Arbor wrote when it started the agent (its process's
	// identity). Its conversation is set where a listing shows it
	// (ownRestartRow): a pause saves it, and tests of that start without.
	tracking.WriteProcess(c, tracking.Written{Pane: tracking.Pane{Server: h.server, Session: "add-b", ID: "%5", First: tracking.Proc{PID: 4242, Start: "S4242"}}, At: time.Now()})
	if !topLevel {
		c.BranchKind, c.ParentAgentID = tree.BranchAgent, r.parent.ID
	}
	r.child = c
	h.sources = map[string]SideSource{"claude:C1": {Fork: "sess-C1", Tail: "User: add b\nAgent: done", Folder: cwt, ListedPane: "%5"}}
	// The child's work: a new file, uncommitted, and an ignored log.
	write(t, filepath.Join(cwt, "b.txt"), "hello\n")
	write(t, filepath.Join(cwt, "debug.log"), "noise\n")
	return r
}

// open presses u on the child and runs everything until the pane waits.
func (r *foldRig) open(t *testing.T) {
	t.Helper()
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if !r.st.AgentFoldOpen() || r.st.fold.Phase != foldReady {
		t.Fatalf("the fold pane is not ready; notice %q", r.h.notice)
	}
}

func (r *foldRig) press(t *testing.T, k string) {
	t.Helper()
	drain(t, r.st, r.st.ConfirmKey(keyOf(k)))
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func branchExists(t *testing.T, repo, b string) bool {
	return git(t, repo, "branch", "--list", b) != ""
}

func TestAgentFoldCommitsSummarizesAndShowsThePane(t *testing.T) {
	r := newFoldRig(t, false)
	r.open(t)
	// (1) the child's changes are a commit on its own branch
	if got := git(t, r.repo, "log", "-1", "--format=%s", "arbor/child"); got != "arbor: fold branch: add b" {
		t.Errorf("child branch tip = %q", got)
	}
	if !strings.Contains(git(t, r.repo, "show", "--stat", "arbor/child"), "b.txt") {
		t.Error("b.txt is not in the fold commit")
	}
	// (2) the summary came from a fork of the child's session; the child itself
	// was never typed into, and nothing was sent anywhere yet
	req := r.fake.LastRequest()
	if req.ForkFrom != "sess-C1" || req.Session != "" || req.OneShot || !req.ChildEnv {
		t.Errorf("summary request = fork %q session %q oneshot %v childenv %v", req.ForkFrom, req.Session, req.OneShot, req.ChildEnv)
	}
	if len(r.h.sends) != 0 || len(r.h.stopCalls) != 0 {
		t.Errorf("sends %v stops %v before y", r.h.sends, r.h.stopCalls)
	}
	// (3) the pane
	view := r.st.AgentFoldView()
	for _, want := range []string{
		foldSummaryText, "from a copy of its session", "committed on arbor/child",
		"Changes since the fork point: 1 files, +1 -0", "b.txt +1 -0",
		"Dry merge into arbor/parent (parent's worktree): clean",
		"deletes these ignored files: debug.log",
		"Merge arbor/child into arbor/parent in ", `y merges, tells parent (starting "Folded from branch: add b:")`, "n cancels",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("pane lacks %q:\n%s", want, view)
		}
	}
	// e edits the summary
	r.press(t, "e")
	if !strings.HasSuffix(r.st.fold.Summary, "(edited)") {
		t.Errorf("summary after e = %q", r.st.fold.Summary)
	}
}

func TestAgentFoldCleanMergeTellsTheParentThenCleansUp(t *testing.T) {
	r := newFoldRig(t, false)
	r.open(t)
	tip := git(t, r.repo, "rev-parse", "arbor/child")
	r.press(t, "y")
	if git(t, r.pwt, "show", "HEAD:b.txt") != "hello" {
		t.Error("the parent's branch does not have b.txt")
	}
	git(t, r.repo, "merge-base", "--is-ancestor", tip, "arbor/parent") // fails the test if not merged
	if len(r.h.sends) != 1 {
		t.Fatalf("sends = %+v", r.h.sends)
	}
	s := r.h.sends[0]
	if s.Key != "claude:P1" || s.Prefix != "Folded from branch: add b: " ||
		!strings.Contains(s.Text, foldSummaryText) || !strings.Contains(s.Text, "now merged") {
		t.Errorf("send = %+v", s)
	}
	if len(r.h.stopCalls) != 1 || r.h.stopCalls[0] != "add-b %5 4242" {
		t.Errorf("stops = %v", r.h.stopCalls)
	}
	if exists(r.cwt) || branchExists(t, r.repo, "arbor/child") {
		t.Error("the child's worktree or branch is still there")
	}
	n := r.h.tree.Get(r.child.ID)
	if n.Status != tree.StatusFolded || n.Summary != foldSummaryText || r.st.AgentFoldOpen() {
		t.Errorf("child node = %v %q, pane open %v", n.Status, n.Summary, r.st.AgentFoldOpen())
	}
	// A poll that no longer lists the child leaves the folded line alone.
	r.h.polled = true
	polled(r.h, lead("P1", "parent", "idle"))
	r.st.SyncClaudeNodes(time.Now())
	r.st.SyncClaudeNodes(time.Now())
	r.st.SyncClaudeNodes(time.Now())
	if n := r.h.tree.Get(r.child.ID); n == nil || n.Status != tree.StatusFolded {
		t.Error("the poll changed the folded line")
	}
}

// Regression: a fold into a parent shown beside Arbor merged, the
// summary was refused, and the only trace was a log line; the notice was cut
// inside the long worktree path. The bottom line now says, in a short line,
// that the parent was not told, and names no folder.
func TestAgentFoldSaysShortlyWhenTheParentWasNotTold(t *testing.T) {
	for _, tc := range []struct {
		name   string
		refuse string // SendToAgent refuses at once
		err    error  // or the send fails on its way
	}{
		{name: "refused", refuse: "It's open beside Arbor: type in it directly"},
		{name: "failed", err: errors.New("the screen changed")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newFoldRig(t, false)
			r.h.sendRefuse, r.h.sendErr = tc.refuse, tc.err
			r.open(t)
			r.press(t, "y")
			if git(t, r.pwt, "show", "HEAD:b.txt") != "hello" {
				t.Fatal("not merged")
			}
			n := r.h.notice
			if !strings.Contains(n, "parent was not told") || !strings.HasPrefix(n, "Folded ") {
				t.Errorf("the notice does not say the parent was not told: %q", n)
			}
			if strings.Contains(n, r.pwt) || strings.Contains(n, "worktrees") {
				t.Errorf("the notice names a folder: %q", n)
			}
		})
	}
}

// A live run: after the fold the Agents view's own "Replied to wm"
// took the bottom line, so the fold's result was gone. The fold's line (what
// was merged, and that the parent was told) is what stays, whichever of the
// send and the cleanup ends first.
func TestAgentFoldResultStaysOnTheBottomLineAfterTheReply(t *testing.T) {
	check := func(t *testing.T, r *foldRig) {
		t.Helper()
		n := r.h.notice
		if !strings.HasPrefix(n, "Folded ") || !strings.Contains(n, "parent was told") || strings.Contains(n, "Replied") {
			t.Errorf("the bottom line is %q, want the fold's result with the parent told", n)
		}
	}
	t.Run("the send ends first", func(t *testing.T) {
		r := newFoldRig(t, false)
		r.open(t)
		r.press(t, "y")
		check(t, r)
	})
	t.Run("the cleanup ends first", func(t *testing.T) {
		r := newFoldRig(t, false)
		r.open(t)
		merged := r.st.ConfirmKey(keyOf("y"))()
		next, _ := updateIn(r.st, merged)
		batch, ok := next().(tea.BatchMsg)
		if !ok || len(batch) != 2 {
			t.Fatalf("after the merge: %T, want the send and the cleanup", next())
		}
		drain(t, r.st, batch[1]) // the cleanup
		drain(t, r.st, batch[0]) // then the send, and the Agents view's line
		check(t, r)
	})
}

func TestAgentFoldDirtyParentOffersTheMergeRequest(t *testing.T) {
	r := newFoldRig(t, false)
	write(t, filepath.Join(r.pwt, "wip.txt"), "parent's own work\n")
	before := git(t, r.pwt, "rev-parse", "HEAD")
	r.open(t)
	if !r.st.fold.Ask || !strings.Contains(r.st.AgentFoldView(), "uncommitted changes") ||
		!strings.Contains(r.st.AgentFoldView(), "y changes no code") {
		t.Fatalf("pane:\n%s", r.st.AgentFoldView())
	}
	r.press(t, "y")
	checkAsked(t, r, before)
	if !exists(filepath.Join(r.pwt, "wip.txt")) || exists(filepath.Join(r.pwt, "b.txt")) {
		t.Error("the parent's files changed")
	}
}

func TestAgentFoldConflictOffersTheMergeRequest(t *testing.T) {
	r := newFoldRig(t, false)
	write(t, filepath.Join(r.pwt, "a.txt"), "parent says two\n")
	git(t, r.pwt, "commit", "-q", "-am", "parent edit")
	write(t, filepath.Join(r.cwt, "a.txt"), "child says three\n")
	before := git(t, r.pwt, "rev-parse", "HEAD")
	r.open(t)
	if !r.st.fold.Ask || !strings.Contains(r.st.AgentFoldView(), "would conflict in a.txt") {
		t.Fatalf("pane:\n%s", r.st.AgentFoldView())
	}
	r.press(t, "y")
	checkAsked(t, r, before)
}

// checkAsked: no code changed, the parent was asked to merge, nothing cleaned up.
func checkAsked(t *testing.T, r *foldRig, parentHead string) {
	t.Helper()
	if got := git(t, r.pwt, "rev-parse", "HEAD"); got != parentHead {
		t.Error("the parent's branch moved")
	}
	if len(r.h.sends) != 1 || r.h.sends[0].Key != "claude:P1" ||
		!strings.Contains(r.h.sends[0].Text, "Please merge branch arbor/child into your branch and resolve conflicts") ||
		!strings.Contains(r.h.sends[0].Text, foldSummaryText) {
		t.Errorf("sends = %+v", r.h.sends)
	}
	if len(r.h.stopCalls) != 0 || !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("the child was cleaned up without a merge")
	}
	if n := r.h.tree.Get(r.child.ID); n.Status == tree.StatusFolded || r.st.AgentFoldOpen() {
		t.Errorf("child %v, pane open %v", n.Status, r.st.AgentFoldOpen())
	}
}

func TestAgentFoldMergeRefusedAtYChangesNothingAndCleansNothing(t *testing.T) {
	r := newFoldRig(t, false)
	r.open(t)
	if r.st.fold.Why != "" {
		t.Fatalf("expected a clean pane, got %q", r.st.fold.Why)
	}
	before := git(t, r.pwt, "rev-parse", "HEAD")
	write(t, filepath.Join(r.pwt, "late.txt"), "the parent wrote this after the pane opened\n")
	r.press(t, "y")
	if git(t, r.pwt, "rev-parse", "HEAD") != before || len(r.h.stopCalls) != 0 || len(r.h.sends) != 0 ||
		!exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Fatal("something changed after a refused merge")
	}
	if !r.st.AgentFoldOpen() || !r.st.fold.Ask {
		t.Fatalf("the pane should now offer the merge request; notice %q", r.h.notice)
	}
}

func TestAgentFoldStopRefusedLeavesTheWorktreeAndBranch(t *testing.T) {
	r := newFoldRig(t, false)
	r.h.stopErr = errors.New("that is not the agent Arbor started: another agent has the name")
	r.open(t)
	r.press(t, "y")
	if git(t, r.pwt, "show", "HEAD:b.txt") != "hello" {
		t.Error("the merge did not happen")
	}
	if !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("the worktree or branch was removed although the agent was not stopped")
	}
	if !strings.Contains(r.h.notice, "not stopped") || !strings.Contains(r.h.notice, "still running") {
		t.Errorf("notice = %q", r.h.notice)
	}
	// Not shown as folded and cleaned up: still a live agent, marked merged.
	n := r.h.tree.Get(r.child.ID)
	if n.Status == tree.StatusFolded || n.MergedNote != foldSummaryText || n.WorktreePath != r.cwt {
		t.Errorf("child node: status %s note %q path %q", n.Status, n.MergedNote, n.WorktreePath)
	}
	if len(r.h.paneAsks) != 0 {
		t.Error("asked about panes in the folder although nothing was stopped")
	}
}

func TestAgentFoldKeepsAWorktreeAPaneIsStillIn(t *testing.T) {
	r := newFoldRig(t, false)
	r.h.panesIn = []string{"shell:%9"}
	r.open(t)
	r.press(t, "y")
	if git(t, r.pwt, "show", "HEAD:b.txt") != "hello" {
		t.Error("the merge did not happen")
	}
	if len(r.h.stopCalls) != 1 || len(r.h.paneAsks) != 1 || r.h.paneAsks[0] != r.cwt+" except %5" {
		t.Errorf("stops %v pane asks %v", r.h.stopCalls, r.h.paneAsks)
	}
	if !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("the worktree or branch was removed although a pane is still in it")
	}
	if !strings.Contains(r.h.notice, "shell:%9 is still in it") {
		t.Errorf("notice = %q", r.h.notice)
	}
	n := r.h.tree.Get(r.child.ID)
	if n.Status != tree.StatusFolded || n.WorktreePath != r.cwt {
		t.Errorf("child node: status %s path %q (the kept folder stays on record)", n.Status, n.WorktreePath)
	}
}

// A project-folder parent counts as at rest only when idle or done: one at a
// permission prompt mid-turn (needs-you) or one whose state is not known yet
// (right after a restart) is refused, at u and again at y.
func TestAgentFoldIntoAProjectFolderParentNeedsItAtRest(t *testing.T) {
	cases := []struct{ state, want string }{
		{"needs-you", "The parent is busy; fold when it stops"},
		{"working", "The parent is busy; fold when it stops"},
		{"", "The parent's state isn't known yet; try again in a moment"},
	}
	for _, c := range cases {
		t.Run("state "+c.state, func(t *testing.T) {
			r := newFoldRigMode(t, rigProjectParent)
			mainBefore := git(t, r.repo, "rev-parse", "main")
			childTip := git(t, r.repo, "rev-parse", "arbor/child")
			r.parent.ClaudeState = c.state
			r.h.cursor = r.child.ID
			startFoldAnswered(t, r.st)
			if r.st.AgentFoldOpen() || r.h.notice != c.want || git(t, r.repo, "rev-parse", "arbor/child") != childTip {
				t.Fatalf("at u: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
			}
			r.parent.ClaudeState = "done" // done is at rest too
			r.open(t)
			r.parent.ClaudeState = c.state
			r.press(t, "y")
			if git(t, r.repo, "rev-parse", "main") != mainBefore || len(r.h.sends) != 0 ||
				r.h.notice != c.want+"; nothing was merged" || !r.st.AgentFoldOpen() {
				t.Fatalf("at y: notice %q", r.h.notice)
			}
		})
	}
}

func TestAgentFoldIntoAProjectFolderParent(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	mainBefore := git(t, r.repo, "rev-parse", "main")
	childTip := git(t, r.repo, "rev-parse", "arbor/child")

	// A parent mid-turn: u is refused before anything is written.
	r.parent.ClaudeState = "working"
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || r.h.notice != "The parent is busy; fold when it stops" ||
		git(t, r.repo, "rev-parse", "arbor/child") != childTip {
		t.Fatalf("busy at u: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}

	// Idle when the pane opens, busy again at y: nothing is merged.
	r.parent.ClaudeState = "idle"
	r.open(t)
	question := "Merge arbor/child into main in " + homeShort(r.repo) + "? y/n"
	if !strings.Contains(r.st.AgentFoldView(), question) || !strings.HasPrefix(r.st.ConfirmHint(), "Merge arbor/child into main? y/n (in ") {
		t.Fatalf("pane:\n%s\nhint %q", r.st.AgentFoldView(), r.st.ConfirmHint())
	}
	r.parent.ClaudeState = "working"
	r.press(t, "y")
	if git(t, r.repo, "rev-parse", "main") != mainBefore || len(r.h.sends) != 0 || !strings.Contains(r.h.notice, "busy") {
		t.Fatalf("busy at y: notice %q", r.h.notice)
	}
	if !r.st.AgentFoldOpen() {
		t.Fatal("the pane closed")
	}

	// Idle: the merge lands in the project folder, with the exact undo line.
	r.parent.ClaudeState = "idle"
	r.press(t, "y")
	if git(t, r.repo, "show", "main:b.txt") != "hello" || !exists(filepath.Join(r.repo, "b.txt")) {
		t.Fatal("main in the project folder does not have b.txt")
	}
	merge := git(t, r.repo, "rev-parse", "main")
	if !strings.Contains(r.h.notice, "merged as "+merge[:10]) || !strings.Contains(r.h.notice, "undo: git reset --merge "+mainBefore) {
		t.Errorf("notice = %q", r.h.notice)
	}
	if strings.Contains(r.h.notice, "ORIG_HEAD") {
		t.Error("the undo line names ORIG_HEAD")
	}
	if len(r.h.sends) != 1 || r.h.sends[0].Key != "claude:P1" || !strings.Contains(r.h.sends[0].Text, "Files changed under you: b.txt") {
		t.Errorf("sends = %+v", r.h.sends)
	}
}

func TestAgentFoldNCancelsWithNothingChanged(t *testing.T) {
	r := newFoldRig(t, false)
	r.open(t)
	parentHead := git(t, r.pwt, "rev-parse", "HEAD")
	childTip := git(t, r.repo, "rev-parse", "arbor/child")
	r.press(t, "n")
	if r.st.AgentFoldOpen() || len(r.h.sends) != 0 || len(r.h.stopCalls) != 0 {
		t.Fatal("n did something")
	}
	if git(t, r.pwt, "rev-parse", "HEAD") != parentHead || git(t, r.repo, "rev-parse", "arbor/child") != childTip ||
		!exists(r.cwt) || r.h.tree.Get(r.child.ID).Status == tree.StatusFolded {
		t.Error("n changed the code, the worktree or the node")
	}
}

func TestAgentFoldTopLevelMergesIntoTheBaseBranch(t *testing.T) {
	r := newFoldRig(t, true)
	r.open(t)
	view := r.st.AgentFoldView()
	if !strings.Contains(view, "Merge arbor/child into main in "+homeShort(r.repo)+"? y/n") || !strings.Contains(view, "p pushes arbor/child") {
		t.Fatalf("pane:\n%s", view)
	}
	r.press(t, "y")
	if git(t, r.repo, "show", "main:b.txt") != "hello" || !exists(filepath.Join(r.repo, "b.txt")) {
		t.Error("main in the project folder does not have b.txt")
	}
	if len(r.h.sends) != 0 || len(r.h.stopCalls) != 1 || exists(r.cwt) || branchExists(t, r.repo, "arbor/child") {
		t.Errorf("sends %v stops %v", r.h.sends, r.h.stopCalls)
	}
}

func TestAgentFoldTopLevelRefusesADirtyOrOtherBranchCheckout(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		spoil      func(t *testing.T, repo string)
	}{
		{"dirty", "uncommitted changes", func(t *testing.T, repo string) { write(t, filepath.Join(repo, "mine.txt"), "x\n") }},
		{"other branch", "is on other, not main", func(t *testing.T, repo string) { git(t, repo, "checkout", "-q", "-b", "other") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newFoldRig(t, true)
			tc.spoil(t, r.repo)
			mainBefore := git(t, r.repo, "rev-parse", "main")
			r.open(t)
			if !strings.Contains(r.st.fold.Why, tc.want) || r.st.fold.Ask {
				t.Fatalf("why = %q ask %v", r.st.fold.Why, r.st.fold.Ask)
			}
			r.press(t, "y")
			if git(t, r.repo, "rev-parse", "main") != mainBefore || len(r.h.stopCalls) != 0 || len(r.h.sends) != 0 || !exists(r.cwt) {
				t.Error("y changed something although the merge is refused")
			}
			if !r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Can't merge") {
				t.Errorf("notice %q", r.h.notice)
			}
			// p tries the pull request; with no remote it says so and changes nothing.
			r.press(t, "p")
			if !strings.Contains(r.h.notice, "No pull request") || !exists(r.cwt) {
				t.Errorf("after p: notice %q", r.h.notice)
			}
		})
	}
}

func TestAgentFoldRefusesTamperedPathsAndBranches(t *testing.T) {
	cases := []struct {
		name  string
		spoil func(r *foldRig)
	}{
		{"path outside the home", func(r *foldRig) { r.child.WorktreePath = r.repo }},
		{"path of another worktree", func(r *foldRig) { r.child.WorktreePath = r.pwt }},
		{"non-arbor branch", func(r *foldRig) { r.child.WorktreeBranch = "main" }},
		{"branch of another worktree", func(r *foldRig) { r.child.WorktreeBranch = "arbor/parent" }},
		{"relative path", func(r *foldRig) { r.child.WorktreePath = "worktrees/p1/child" }},
		{"parent path outside the home", func(r *foldRig) { r.parent.WorktreePath = r.repo }},
		{"parent branch not arbor", func(r *foldRig) { r.parent.WorktreeBranch = "main" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newFoldRig(t, false)
			childTip := git(t, r.repo, "rev-parse", "arbor/child")
			tc.spoil(r)
			r.h.cursor = r.child.ID
			startFoldAnswered(t, r.st)
			if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "not folding") && !strings.Contains(r.h.notice, "Only an agent") {
				t.Fatalf("not refused: notice %q", r.h.notice)
			}
			if git(t, r.repo, "rev-parse", "arbor/child") != childTip || r.fake.RequestCount() != 0 {
				t.Error("something was committed or summarized")
			}
		})
	}
	// The worktree checked out on a branch other than the saved one.
	r := newFoldRig(t, false)
	git(t, r.cwt, "checkout", "-q", "-b", "arbor/sneaky")
	r.h.cursor = r.child.ID
	startFoldAnswered(t, r.st)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "not the saved branch") {
		t.Fatalf("notice %q", r.h.notice)
	}
}

// startFoldAnswered is u, then y on its first question ("Fold X into Y?"),
// the way the owner starts a fold: the tests below are about what comes
// after that question. A branch merged by hand, or the finish pane, is left
// at its own question.
func startFoldAnswered(t *testing.T, st *State) {
	t.Helper()
	drain(t, st, st.StartFold())
	if f := st.fold; f != nil && f.Mode == modeFold && f.Phase == foldAsking && !f.HandMerged {
		drain(t, st, st.AgentFoldKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}))
	}
}

// u asks before it writes anything: the child's uncommitted work stays
// uncommitted, and no summary is asked for, until y; n changes nothing.
func TestAgentFoldAsksBeforeItCommits(t *testing.T) {
	r := newFoldRig(t, true)
	tip := git(t, r.cwt, "rev-parse", "HEAD")
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.StartFold())
	if !r.st.AgentFoldOpen() || r.st.fold.Phase != foldAsking {
		t.Fatalf("u did not ask first; notice %q", r.h.notice)
	}
	if want := "Fold branch: add b into main? y/n"; !strings.HasPrefix(r.h.notice, want) || !strings.HasPrefix(r.st.ConfirmHint(), want) {
		t.Errorf("question %q (hint %q), want it to start with %q", r.h.notice, r.st.ConfirmHint(), want)
	}
	if git(t, r.cwt, "rev-parse", "HEAD") != tip || git(t, r.cwt, "status", "--porcelain") == "" {
		t.Fatal("u committed the child's work before y")
	}
	if len(r.fake.Requests) != 0 {
		t.Error("u asked for a summary before y")
	}
	r.press(t, "n")
	if r.st.AgentFoldOpen() || git(t, r.cwt, "rev-parse", "HEAD") != tip || !exists(r.cwt) {
		t.Errorf("n changed something; notice %q", r.h.notice)
	}
}

// A branch merged into its base by hand: u says so and offers only to clean
// up; y stops the agent and removes its worktree and branch, and merges
// nothing (it once committed, summarized and dry-merged it again).
func TestAgentFoldOfABranchMergedByHandOffersOnlyTheCleanup(t *testing.T) {
	r := newFoldRig(t, true)
	git(t, r.cwt, "add", "-A")
	git(t, r.cwt, "commit", "-q", "-m", "child work")
	git(t, r.repo, "merge", "-q", "--no-ff", "-m", "merged by hand", "arbor/child")
	mainBefore := git(t, r.repo, "rev-parse", "main")
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.StartFold())
	if !r.st.AgentFoldOpen() || !r.st.fold.HandMerged {
		t.Fatalf("u did not see the hand merge; notice %q", r.h.notice)
	}
	if !strings.Contains(r.h.notice, "already in main (merged by hand). Clean up? y/n") {
		t.Errorf("notice %q", r.h.notice)
	}
	if view := r.st.AgentFoldView(); !strings.Contains(view, "merged by hand") || strings.Contains(view, "Merge arbor/child") {
		t.Errorf("pane:\n%s", view)
	}
	r.press(t, "y")
	if git(t, r.repo, "rev-parse", "main") != mainBefore {
		t.Error("the cleanup merged something")
	}
	if len(r.fake.Requests) != 0 {
		t.Error("the cleanup asked for a summary")
	}
	if len(r.h.stopCalls) != 1 || exists(r.cwt) || branchExists(t, r.repo, "arbor/child") {
		t.Errorf("not cleaned up: stops %v, folder there %v; notice %q", r.h.stopCalls, exists(r.cwt), r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n == nil || n.Status != tree.StatusFolded {
		t.Errorf("the child is not folded: %+v", n)
	}
	if !strings.Contains(r.h.notice, "merged by hand") {
		t.Errorf("notice %q", r.h.notice)
	}
}

// A branch with no commits of its own and a clean folder has nothing to
// fold: u says so in those words, not "merged by hand", and offers the
// cleanup; with the fork point recorded and without (the reflog says where
// the branch started).
func TestAgentFoldOfABranchWithNoCommitsSaysSo(t *testing.T) {
	for _, fork := range []bool{true, false} {
		r := newFoldRig(t, true)
		if err := os.Remove(filepath.Join(r.cwt, "b.txt")); err != nil {
			t.Fatal(err)
		}
		if !fork {
			r.child.ForkPoint = ""
		}
		r.h.cursor = r.child.ID
		drain(t, r.st, r.st.StartFold())
		if !r.st.AgentFoldOpen() || !r.st.fold.NoOwn {
			t.Fatalf("fork %v: not seen as no commits of its own; notice %q", fork, r.h.notice)
		}
		if want := "branch: add b has no commits of its own to fold. Clean up? y/n"; !strings.HasPrefix(r.h.notice, want) || strings.Contains(r.h.notice, "merged by hand") {
			t.Errorf("fork %v: notice %q, want it to start with %q", fork, r.h.notice, want)
		}
		r.press(t, "y")
		if exists(r.cwt) || branchExists(t, r.repo, "arbor/child") {
			t.Errorf("fork %v: not cleaned up; notice %q", fork, r.h.notice)
		}
	}
}

// A fast-forward merge by hand of an agent with no recorded fork point (a
// c-started agent) is seen too: its branch head is in main, so u offers
// only the cleanup.
func TestAgentFoldSeesAFastForwardHandMerge(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.ForkPoint = ""
	git(t, r.cwt, "add", "-A")
	git(t, r.cwt, "commit", "-q", "-m", "child work")
	git(t, r.repo, "merge", "-q", "--ff-only", "arbor/child")
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.StartFold())
	if !r.st.AgentFoldOpen() || !r.st.fold.HandMerged || r.st.fold.NoOwn || !strings.Contains(r.h.notice, "(merged by hand). Clean up? y/n") {
		t.Fatalf("the fast-forward merge was not seen as merged by hand; notice %q", r.h.notice)
	}
	r.press(t, "y")
	if exists(r.cwt) || branchExists(t, r.repo, "arbor/child") {
		t.Errorf("not cleaned up; notice %q", r.h.notice)
	}
}
