package gitwork

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

type madeRig struct {
	g               *Git
	repo, home, tip string
}

func madeGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-C", dir}, args...)...)
	cmd.Env = gitEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func madeRepo(t *testing.T) string {
	t.Helper()
	repo := realPath(t.TempDir())
	madeGit(t, repo, "init", "-q", "-b", "main")
	for _, text := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		madeGit(t, repo, "add", "-A")
		madeGit(t, repo, "commit", "-q", "-m", text)
	}
	return repo
}

func newMadeRig(t *testing.T) *madeRig {
	t.Helper()
	r := &madeRig{repo: madeRepo(t), home: realPath(t.TempDir())}
	t.Setenv("GROK_HOME", r.home)
	g, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r.g, r.tip = g, madeGit(t, r.repo, "rev-parse", "HEAD")
	return r
}

func (r *madeRig) at(name string) string { return filepath.Join(r.home, "worktrees", "part", name) }

func (r *madeRig) make(t *testing.T, repo, path string, more ...string) string {
	t.Helper()
	madeGit(t, repo, append([]string{"worktree", "add", "-q"}, append(more, path, "main")...)...)
	return path
}

func (r *madeRig) taken(t *testing.T, name string) string {
	t.Helper()
	path, branch, err := r.g.TakeMade(context.Background(), r.repo, r.repo, r.make(t, r.repo, r.at(name), "--detach"), name, r.tip)
	if err != nil || branch != "arbor/"+name || path != r.at(name) {
		t.Fatalf("%q %q %v", path, branch, err)
	}
	return path
}

func TestACopysWorktreeIsTakenOnlyWhenEveryCheckPasses(t *testing.T) {
	r := newMadeRig(t)
	path := r.taken(t, "good-one")
	if on := madeGit(t, path, "symbolic-ref", "--short", "HEAD"); on != "arbor/good-one" {
		t.Errorf("on %q", on)
	}
	if err := CheckMade(context.Background(), path, "arbor/good-one", r.repo); err != nil {
		t.Error(err)
	}
	other := madeRepo(t)
	outside := filepath.Join(realPath(t.TempDir()), "part", "out-side")
	link := r.at("linked")
	r.make(t, r.repo, filepath.Join(r.home, "elsewhere", "part", "linked"), "--detach")
	if err := os.Symlink(filepath.Join(r.home, "elsewhere", "part", "linked"), link); err != nil {
		t.Fatal(err)
	}
	r.make(t, r.repo, r.at("real-one"), "--detach")
	if err := os.Symlink(filepath.Dir(r.at("x")), filepath.Join(r.home, "worktrees", "alias")); err != nil {
		t.Fatal(err)
	}
	alone := r.at("alone")
	if err := os.MkdirAll(alone, 0o700); err != nil {
		t.Fatal(err)
	}
	madeGit(t, alone, "init", "-q", "-b", "main")
	plain := r.at("plain")
	if err := os.MkdirAll(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	madeGit(t, r.repo, "branch", "arbor/used")
	for name, c := range map[string]struct{ path, parent, slug, commit, why string }{
		"another folder in the program's home": {r.make(t, r.repo, filepath.Join(r.home, "sessions", "part", "in-home"), "--detach"), r.repo, "in-home", r.tip, "in no agent program's worktrees folder"},
		"right below the worktrees folder":     {r.make(t, r.repo, filepath.Join(r.home, "worktrees", "too-high"), "--detach"), r.repo, "too-high", r.tip, "not directly in a repository's folder"},
		"deeper than a worktree":               {r.make(t, r.repo, filepath.Join(r.at("deep"), "deeper"), "--detach"), r.repo, "deeper", r.tip, "not directly in a repository's folder"},
		"outside the program's home":           {r.make(t, r.repo, outside, "--detach"), r.repo, "out-side", r.tip, "in no agent program's worktrees folder"},
		"a symlink":                            {link, r.repo, "linked", r.tip, "a link on its path"},
		"through a linked folder":              {filepath.Join(r.home, "worktrees", "alias", "real-one"), r.repo, "real-one", r.tip, "a link on its path"},
		"a .. path":                            {r.home + "/worktrees/part/x/../real-one", r.repo, "real-one", r.tip, "not a clean absolute path"},
		"a worktree of another repo":           {r.make(t, other, r.at("strange"), "--detach"), r.repo, "strange", r.tip, "another repository"},
		"a repository of its own":              {alone, r.repo, "alone", r.tip, "a repository of its own"},
		"a plain folder":                       {plain, r.repo, "plain", r.tip, "not the top of a git worktree"},
		"nothing there":                        {r.at("not-there"), r.repo, "not-there", r.tip, "it is gone"},
		"another name":                         {r.at("real-one"), r.repo, "wanted", r.tip, "its name is not the one"},
		"the parent's folder":                  {r.make(t, r.repo, r.at("parent-one"), "--detach"), r.at("parent-one"), "parent-one", r.tip, "the folder of the agent it was branched from"},
		"another commit":                       {r.make(t, r.repo, r.at("behind"), "--detach"), r.repo, "behind", r.tip + "~1", "not at the snapshot's commit"},
		"on a branch already":                  {r.make(t, r.repo, r.at("own-branch"), "-b", "mine"), r.repo, "own-branch", r.tip, "on the branch mine already"},
		"a branch of that name":                {r.make(t, r.repo, r.at("used"), "--detach"), r.repo, "used", r.tip, "already exists"},
		"the project itself":                   {r.repo, r.home, filepath.Base(r.repo), r.tip, "in no agent program's worktrees folder"},
	} {
		before := madeGit(t, r.repo, "branch", "--list", "arbor/*")
		if _, _, err := r.g.TakeMade(context.Background(), r.repo, c.parent, c.path, c.slug, c.commit); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want %q", name, err, c.why)
		}
		if after := madeGit(t, r.repo, "branch", "--list", "arbor/*"); after != before {
			t.Errorf("%s: branches %q, were %q", name, after, before)
		}
	}
}

func TestOnlyTheRecordedFolderOnItsBranchCountsAsArborsOwn(t *testing.T) {
	r, ctx := newMadeRig(t), context.Background()
	good := r.taken(t, "good-one")
	if _, err := r.g.Snapshot(ctx, good, "p"); err != nil {
		t.Error(err)
	}
	if _, err := r.g.MergeBase(ctx, good, "main"); err != nil {
		t.Error(err)
	}
	byHand := r.make(t, r.repo, r.at("by-hand"), "--detach")
	ownBranch := r.make(t, r.repo, r.at("their-work"), "-b", "their-work")
	for name, path := range map[string]string{"one the person made with grok": byHand, "one on the person's branch": ownBranch, "a .. path": r.home + "/worktrees/part/x/../good-one"} {
		if _, err := r.g.CommitAll(ctx, path, "m"); err == nil {
			t.Errorf("%s: committed in", name)
		}
		if err := r.g.RemoveWorktree(ctx, r.repo, path, RemoveDiscard); err == nil {
			t.Errorf("%s: removed", name)
		}
		if err := CheckMade(ctx, path, "arbor/"+filepath.Base(path), r.repo); err == nil && name != "a .. path" {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, err := range map[string]error{
		"another branch in the record": CheckMade(ctx, good, "arbor/other", r.repo),
		"no branch in the record":      CheckMade(ctx, good, "", r.repo),
		"another project":              CheckMade(ctx, good, "arbor/good-one", madeRepo(t)),
		"no project":                   CheckMade(ctx, good, "arbor/good-one", ""),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	t.Setenv("GROK_HOME", t.TempDir())
	if err := CheckMade(ctx, good, "arbor/good-one", r.repo); err == nil {
		t.Error("accepted once the program's home is another one")
	}
}

func installFakeGrok(t *testing.T, home string) {
	t.Helper()
	bin := t.TempDir()
	if err := testkit.InstallFakeGrok(bin, home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func grokCalls(t *testing.T, home string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(home, "calls.log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTheProgramThatMadeAWorktreeRemovesItAndTheBranchStays(t *testing.T) {
	r, ctx := newMadeRig(t), context.Background()
	installFakeGrok(t, r.home)
	path := r.taken(t, "good-one")
	if err := os.WriteFile(filepath.Join(path, "new.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.g.RemoveWorktree(ctx, r.repo, path, RemoveAfterFold); err == nil || !strings.Contains(err.Error(), "uncommitted or untracked") || grokCalls(t, r.home) != "" {
		t.Fatalf("with an unsaved file: %v, calls %q", err, grokCalls(t, r.home))
	}
	if _, err := r.g.CommitAll(ctx, path, "keep it"); err != nil {
		t.Fatal(err)
	}
	open := filepath.Join(r.home, "active_sessions.json")
	row := []byte(`[{"session_id":"a","pid":` + strconv.Itoa(os.Getpid()) + `,"cwd":"` + path + `"}]`)
	if err := os.WriteFile(open, row, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.g.RemoveWorktree(ctx, r.repo, path, RemoveAfterFold); err == nil || !strings.Contains(err.Error(), "Grok Build kept it: kept: "+path+"  (in use") {
		t.Fatalf("while a session is open in it: %v", err)
	}
	if _, err := os.Stat(filepath.Join(path, "new.txt")); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(open)
	if err := r.g.RemoveWorktree(ctx, r.repo, path, RemoveAfterFold); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder: %v", err)
	}
	if got := grokCalls(t, r.home); got != "worktree rm good-one\nworktree rm good-one\n" {
		t.Errorf("grok ran %q", got)
	}
	if got := madeGit(t, r.repo, "show", "arbor/good-one:new.txt"); got != "x" {
		t.Errorf("the branch holds %q", got)
	}
	if err := r.g.AddWorktree(ctx, r.repo, path, "arbor/good-one"); !errors.Is(err, ErrMadeGone) {
		t.Errorf("put back: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder is back: %v", err)
	}
}

func TestAWorktreeWhoseNameAnotherRepositoryHasTooIsNotRemovedByName(t *testing.T) {
	r, ctx := newMadeRig(t), context.Background()
	installFakeGrok(t, r.home)
	path := r.taken(t, "good-one")
	r.make(t, madeRepo(t), filepath.Join(r.home, "worktrees", "other", "good-one"), "--detach")
	if err := r.g.RemoveWorktree(ctx, r.repo, path, RemoveAfterFold); err == nil || !strings.Contains(err.Error(), "2 worktrees named good-one") || grokCalls(t, r.home) != "" {
		t.Errorf("%v, calls %q", err, grokCalls(t, r.home))
	}
}

func TestANameTheProgramHasAlreadyIsNotAskedForAgain(t *testing.T) {
	r, ctx, k := newMadeRig(t), context.Background(), programs.ByID(programs.IDGrok)
	if got, err := r.g.UniqueMadeSlug(ctx, r.repo, "p1", "good-one", k); err != nil || got != "good-one" {
		t.Fatalf("%q %v", got, err)
	}
	path := r.make(t, r.repo, r.at("good-one"), "--detach")
	if got, err := r.g.UniqueMadeSlug(ctx, r.repo, "p1", "good-one", k); err != nil || got != "good-one-2" {
		t.Errorf("%q %v", got, err)
	}
	if got, err := r.g.UniqueSlug(ctx, r.repo, "p1", "good-one"); err != nil || got != "good-one" {
		t.Errorf("for Arbor's own worktrees: %q %v", got, err)
	}
	if got, err := r.g.FindMade(ctx, r.repo, "good-one", k); err != nil || got != path {
		t.Errorf("found %q %v", got, err)
	}
	if got, err := r.g.FindMade(ctx, r.repo, "good-two", k); err != nil || got != "" {
		t.Errorf("found %q %v", got, err)
	}
}

func TestACopyOnAnotherBranchIsRefusedWithThatReasonFirst(t *testing.T) {
	r, ctx := newMadeRig(t), context.Background()
	path := r.taken(t, "good-one")
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"switch", "-q", "-c", "their-idea"}, "the worktree is on the branch their-idea, not on arbor/good-one"},
		{[]string{"switch", "-q", "--detach"}, "the worktree is on no branch now, not on arbor/good-one"},
	} {
		madeGit(t, path, c.args...)
		_, diffErr := r.g.Diff(ctx, path, "main", 0)
		_, commitErr := r.g.CommitAll(ctx, path, "m")
		for what, err := range map[string]error{"diff": diffErr, "commit": commitErr, "check": CheckMade(ctx, path, "arbor/good-one", r.repo)} {
			if err == nil || err.Error() != c.want {
				t.Errorf("%s: %v, want %q", what, err, c.want)
			}
		}
	}
	madeGit(t, path, "switch", "-q", "arbor/good-one")
	if _, err := r.g.Diff(ctx, path, "main", 0); err != nil {
		t.Error(err)
	}
}

func TestTheRemovalFindsTheProgramsFolderWrittenWithATilde(t *testing.T) {
	home := realPath(t.TempDir())
	t.Setenv("HOME", home)
	r, ctx := newMadeRig(t), context.Background()
	r.home = filepath.Join(home, "mine")
	if err := os.MkdirAll(r.home, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GROK_HOME", "~/mine")
	installFakeGrok(t, r.home)
	path := r.taken(t, "good-one")
	if err := r.g.RemoveWorktree(ctx, r.repo, path, RemoveAfterFold); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder: %v", err)
	}
}
