package gitwork

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The fold pane checked that the target is on its planned branch, and then
// passes that branch to MergeInto. If the user switches branch in the small
// gap between the two, MergeInto must see it from the very start (it must not
// take whatever branch is checked out now as its baseline).
func TestMergeIntoRefusesWhenTargetIsNotOnThePlannedBranch(t *testing.T) {
	e := newEnv(t)
	child := e.agent(t, "child")
	commitIn(t, child, "one.txt", "1\n")
	shown := tip(t, e.repo, "arbor/child")

	rawGit(t, e.repo, "checkout", "-q", "-b", "elsewhere") // the switch, after the fold's own check

	_, err := e.g.MergeInto(ctx, e.repo, "main", "arbor/child", shown, "m")
	if !errors.Is(err, ErrTargetMoved) {
		t.Fatalf("err = %v, want ErrTargetMoved", err)
	}
	if got := rawGit(t, e.repo, "rev-list", "--merges", "--all"); got != "" {
		t.Fatalf("a merge commit exists: %q", got)
	}
	if _, statErr := os.Stat(filepath.Join(e.repo, "one.txt")); statErr == nil {
		t.Fatal("the child's file reached the target")
	}
	// On its planned branch the same merge goes through.
	rawGit(t, e.repo, "checkout", "-q", "main")
	if _, err := e.g.MergeInto(ctx, e.repo, "main", "arbor/child", shown, "m"); err != nil {
		t.Fatal(err)
	}
}
