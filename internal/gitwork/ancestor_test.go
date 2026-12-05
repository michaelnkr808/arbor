package gitwork

import (
	"path/filepath"
	"testing"
)

func TestIsAncestor(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "kid")
	if ok, err := e.g.IsAncestor(ctx, e.repo, "arbor/kid", "main", ""); err != nil || !ok {
		t.Fatalf("a branch with no commits of its own is in main: %v %v", ok, err)
	}
	write(t, filepath.Join(wt, "n.txt"), "new\n")
	rawGit(t, wt, "add", "-A")
	rawGit(t, wt, "commit", "-q", "-m", "kid work")
	if ok, err := e.g.IsAncestor(ctx, e.repo, "arbor/kid", "main", ""); err != nil || ok {
		t.Fatalf("unmerged work must say false: %v %v", ok, err)
	}
	rawGit(t, e.repo, "merge", "-q", "--no-ff", "-m", "merge", "arbor/kid")
	if ok, err := e.g.IsAncestor(ctx, e.repo, "arbor/kid", "main", ""); err != nil || !ok {
		t.Fatalf("merged work must say true: %v %v", ok, err)
	}
	// main moving on does not change the answer
	write(t, filepath.Join(e.repo, "later.txt"), "x\n")
	rawGit(t, e.repo, "add", "-A")
	rawGit(t, e.repo, "commit", "-q", "-m", "later")
	if ok, err := e.g.IsAncestor(ctx, e.repo, "arbor/kid", "main", ""); err != nil || !ok {
		t.Fatalf("still merged after main moved: %v %v", ok, err)
	}
}

func TestIsAncestorRefusesAnAliasOfTheBranchItself(t *testing.T) {
	e := newEnv(t)
	e.agent(t, "kid")
	rawGit(t, e.repo, "symbolic-ref", "refs/heads/alias", "refs/heads/arbor/kid")
	if ok, err := e.g.IsAncestor(ctx, e.repo, "arbor/kid", "alias", ""); err == nil || ok {
		t.Fatalf("an alias of the branch itself: ok %v err %v, want a refusal", ok, err)
	}
}

func TestIsAncestorRefusesWhatItShould(t *testing.T) {
	e := newEnv(t)
	e.agent(t, "kid")
	e.agent(t, "other")
	cases := []struct{ branch, into, parent string }{
		{"main", "arbor/kid", ""},        // not an arbor branch
		{"arbor/kid", "arbor/kid", ""},   // itself
		{"arbor/kid", "arbor/other", ""}, // an arbor target that is not the recorded parent
		{"arbor/kid", "-x", ""},          // looks like an option
		{"arbor/kid", "a..b", ""},
		{"arbor/gone", "main", ""}, // missing branch
		{"arbor/kid", "nope", ""},  // missing target
	}
	for _, c := range cases {
		if ok, err := e.g.IsAncestor(ctx, e.repo, c.branch, c.into, c.parent); err == nil || ok {
			t.Errorf("%+v: ok %v err %v, want a refusal", c, ok, err)
		}
	}
	if _, err := e.g.IsAncestor(ctx, e.repo, "arbor/kid", "arbor/other", "arbor/other"); err != nil {
		t.Errorf("the recorded parent is allowed: %v", err)
	}
}
