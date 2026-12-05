package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// pollAndLook runs one poll and delivers what it started, except the tick that
// would start the next poll.
func pollAndLook(t *testing.T, e *claudeEnv) {
	t.Helper()
	for _, msg := range messages(e.poll(t)) {
		if _, tick := msg.(agentsview.ClaudeTickMsg); !tick {
			e.m.Update(msg)
		}
	}
}

// A child whose parent was asked to merge it: one poll that finds the child's
// branch inside the parent's flips the row to "merged by parent", and u then
// opens the finish pane (nothing is stopped or removed before y).
func TestPollNoticesTheParentsMergeAndUOpensTheFinishPane(t *testing.T) {
	e := newClaudeEnv(t)
	repo := e.a.Path
	if err := os.RemoveAll(filepath.Join(repo, ".git")); err != nil { // the rig's stand-in folder
		t.Fatal(err)
	}
	diffGit(t, repo, "init", "-q", "-b", "main")
	diffGit(t, repo, "config", "user.name", "T")
	diffGit(t, repo, "config", "user.email", "t@example.com")
	putFile(t, filepath.Join(repo, "a.txt"), "one\n")
	diffGit(t, repo, "add", "-A")
	diffGit(t, repo, "commit", "-q", "-m", "init")
	g, err := gitwork.New(e.ws.Home())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pwt, pbr, err := g.CreateWorktree(ctx, repo, e.a.ID, "parent", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	fork := diffGit(t, pwt, "rev-parse", "HEAD")
	cwt, cbr, err := g.CreateWorktree(ctx, repo, e.a.ID, "child", fork)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{pwt, cwt} {
		diffGit(t, d, "config", "user.name", "T")
		diffGit(t, d, "config", "user.email", "t@example.com")
	}
	e.listing(finished("pppp1111", "parent", pwt), finished("cccc2222", "child", cwt))
	parent := addClaudeNode(t, e.m, "pppp1111", "parent", "idle")
	child := addClaudeNode(t, e.m, "cccc2222", "child", "idle")
	parent.WorktreePath, parent.WorktreeBranch, parent.BaseBranch, parent.ForkPoint = pwt, pbr, "main", fork
	child.WorktreePath, child.WorktreeBranch, child.BaseBranch, child.ForkPoint = cwt, cbr, "main", fork
	child.BranchKind, child.ParentAgentID, child.Kept = tree.BranchAgent, parent.ID, true
	child.MergeAsked = "asked" // the parent was asked to merge it

	// The child's work is committed on its branch; the parent has not merged it yet.
	putFile(t, filepath.Join(cwt, "b.txt"), "hello\n")
	diffGit(t, cwt, "add", "-A")
	diffGit(t, cwt, "commit", "-q", "-m", "child work")
	pollAndLook(t, e)
	if child.MergedByParent {
		t.Fatal("marked merged before the parent merged it")
	}

	// The parent merges; the next poll notices.
	diffGit(t, pwt, "merge", "-q", "--no-ff", "-m", "merge child", cbr)
	pollAndLook(t, e)
	if !child.MergedByParent {
		t.Fatal("the poll did not notice the parent's merge")
	}

	e.m.cursorID = child.ID
	ucmd := e.m.tv.StartFold() // what u does on the one screen (oneTreeAction)
	feed(e.m, ucmd)
	if !e.m.tv.AgentFoldOpen() || !strings.Contains(e.m.tv.AgentFoldView(), "Finish the fold of") {
		t.Fatalf("u did not open the finish pane; notice %q", e.m.notice)
	}
	if _, err := os.Stat(cwt); err != nil {
		t.Error("the child's folder changed before y")
	}
}
