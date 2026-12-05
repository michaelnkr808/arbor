package gitwork

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The checks before a merge take a moment. If the folder being merged into
// changes branch, or gets a new commit, in that moment, the merge must be
// refused and nothing merged. beforeMerge lets the test make that change at
// exactly the right time.
func TestMergeIntoRefusesWhenTargetMovesDuringChecks(t *testing.T) {
	cases := map[string]func(t *testing.T, repo string){
		"branch switched": func(t *testing.T, repo string) {
			rawGit(t, repo, "checkout", "-q", "-b", "elsewhere")
		},
		"HEAD moved": func(t *testing.T, repo string) {
			commitIn(t, repo, "late.txt", "late\n")
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			child := e.agent(t, "child")
			commitIn(t, child, "one.txt", "1\n")
			shown := tip(t, e.repo, "arbor/child")
			e.g.beforeMerge = func() { change(t, e.repo) }

			_, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", shown, "m")
			if !errors.Is(err, ErrTargetMoved) {
				t.Fatalf("err = %v, want ErrTargetMoved", err)
			}
			if got := rawGit(t, e.repo, "rev-list", "--merges", "--all"); got != "" {
				t.Fatalf("a merge commit exists: %q", got)
			}
			if _, statErr := os.Stat(filepath.Join(e.repo, "one.txt")); statErr == nil {
				t.Fatal("the child's file reached the target")
			}
		})
	}
}
