package gitwork

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

// rawGit runs plain git for test setup and checks, in a hermetic environment.
func rawGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type env struct {
	g    *Git
	home string
	repo string
}

// newEnv makes a temp Arbor home and a temp repo on main with two files.
func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, repo, "init", "-q", "-b", "main")
	rawGit(t, repo, "config", "user.name", "T")
	rawGit(t, repo, "config", "user.email", "t@example.com")
	write(t, filepath.Join(repo, "f.txt"), "a\nb\nc\n")
	write(t, filepath.Join(repo, "k.txt"), "keep\n")
	write(t, filepath.Join(repo, ".gitignore"), "ignored/\n*.log\n")
	rawGit(t, repo, "add", "-A")
	rawGit(t, repo, "commit", "-q", "-m", "init")
	g, err := New(home)
	if err != nil {
		t.Fatal(err)
	}
	return &env{g: g, home: home, repo: repo}
}

// agent creates a worktree + branch from HEAD of the repo and returns its path.
func (e *env) agent(t *testing.T, slug string) string {
	t.Helper()
	wt, br, err := e.g.CreateWorktree(ctx, e.repo, "p1", slug, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if br != "arbor/"+slug {
		t.Fatalf("branch = %q", br)
	}
	return wt
}

func commitIn(t *testing.T, dir, file, content string) {
	t.Helper()
	write(t, filepath.Join(dir, file), content)
	rawGit(t, dir, "add", "-A")
	rawGit(t, dir, "commit", "-q", "-m", "edit "+file)
}

func TestCreateWorktreeAndUniqueSlug(t *testing.T) {
	e := newEnv(t)
	slug, err := e.g.UniqueSlug(ctx, e.repo, "p1", "Fix the Login Bug!")
	if err != nil || slug != "fix-the-login-bug" {
		t.Fatalf("slug = %q, %v", slug, err)
	}
	wt, br, err := e.g.CreateWorktree(ctx, e.repo, "p1", slug, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(e.g.Home(), "worktrees", "p1", slug); wt != want {
		t.Fatalf("worktree = %q, want %q", wt, want)
	}
	if got := rawGit(t, wt, "rev-parse", "--abbrev-ref", "HEAD"); got != br {
		t.Fatalf("worktree is on %q", got)
	}
	// The slug is not reused while its branch exists, even if the folder is gone.
	again, err := e.g.UniqueSlug(ctx, e.repo, "p1", "Fix the login bug")
	if err != nil || again != "fix-the-login-bug-2" {
		t.Fatalf("second slug = %q, %v", again, err)
	}
	if err := e.g.RemoveWorktree(ctx, e.repo, wt, RemoveDiscard); err != nil {
		t.Fatal(err)
	}
	again, _ = e.g.UniqueSlug(ctx, e.repo, "p1", "Fix the login bug")
	if again != "fix-the-login-bug-2" {
		t.Fatalf("slug reused while branch exists: %q", again)
	}
	// Creating over an existing branch is refused.
	if _, _, err := e.g.CreateWorktree(ctx, e.repo, "p1", slug, "HEAD"); err == nil {
		t.Fatal("create over an existing branch succeeded")
	}
	// Unsafe parts are refused.
	for _, bad := range []string{"../x", "a/b", "Upper", ""} {
		if _, _, err := e.g.CreateWorktree(ctx, e.repo, "p1", bad, "HEAD"); err == nil {
			t.Errorf("slug %q accepted", bad)
		}
	}
	if _, _, err := e.g.CreateWorktree(ctx, e.repo, "../p", "ok", "HEAD"); err == nil {
		t.Error("project id ../p accepted")
	}
	if _, _, err := e.g.CreateWorktree(ctx, e.repo, "p1", "opt", "--detach"); err == nil {
		t.Error("an option as the commit was accepted")
	}
}

func TestRefusals(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "a1")
	outside := filepath.Join(t.TempDir(), "p1", "evil")
	if err := os.MkdirAll(filepath.Dir(outside), 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, e.repo, "worktree", "add", "-q", "-b", "arbor/evil", outside)
	link := filepath.Join(e.g.Home(), "worktrees", "p1", "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	inRepo := e.repo

	pathCases := map[string]func(p string) error{
		"Snapshot":  func(p string) error { _, err := e.g.Snapshot(ctx, p, "x"); return err },
		"Diff":      func(p string) error { _, err := e.g.Diff(ctx, p, "HEAD", 0); return err },
		"DiffStat":  func(p string) error { _, _, err := e.g.DiffStat(ctx, p, "HEAD"); return err },
		"CommitAll": func(p string) error { _, err := e.g.CommitAll(ctx, p, "m"); return err },
		"Remove":    func(p string) error { return e.g.RemoveWorktree(ctx, e.repo, p, RemoveDiscard) },
		"Add":       func(p string) error { return e.g.AddWorktree(ctx, e.repo, p, "arbor/a1") },
		"Push":      func(p string) error { return e.g.Push(ctx, p, "origin", "arbor/evil") },
		"PR": func(p string) error {
			_, err := e.g.PRCreateIn(ctx, p, "acme/app", "arbor/a1", "main", "t", "b")
			return err
		},
		"Ignored": func(p string) error { _, err := e.g.IgnoredFiles(ctx, p); return err },
	}
	for name, fn := range pathCases {
		for label, p := range map[string]string{"outside": outside, "repo": inRepo, "symlink": link, "home": e.g.Home(), "relative": "worktrees/p1/a1"} {
			if err := fn(p); !errors.Is(err, ErrOutsideHome) {
				t.Errorf("%s with a %s path: err = %v, want ErrOutsideHome", name, label, err)
			}
		}
	}
	// Nothing outside was touched.
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("the outside worktree was removed")
	}

	branchCases := map[string]func(b string) error{
		"Add":    func(b string) error { return e.g.AddWorktree(ctx, e.repo, wt, b) },
		"Delete": func(b string) error { return e.g.DeleteBranch(ctx, e.repo, b, "main", "") },
		"Dry":    func(b string) error { _, err := e.g.DryMerge(ctx, e.repo, "main", b); return err },
		"Merge": func(b string) error {
			_, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), b, "HEAD", "m")
			return err
		},
		"Push": func(b string) error { return e.g.Push(ctx, wt, "origin", b) },
	}
	for name, fn := range branchCases {
		for _, b := range []string{"main", "feature/x", "arbor", "arbor/", "arbor/a/b", "arbor/../main", "arbor/-x", "arbor/A", "refs/heads/arbor/a1", "-D", ""} {
			if err := fn(b); !errors.Is(err, ErrNotArborBranch) {
				t.Errorf("%s with branch %q: err = %v, want ErrNotArborBranch", name, b, err)
			}
		}
	}

	// A worktree whose checked-out branch is not arbor/* is refused by the
	// operations that act on the checked-out branch.
	rawGit(t, wt, "checkout", "-q", "-b", "feature")
	if _, err := e.g.CommitAll(ctx, wt, "m"); !errors.Is(err, ErrNotArborBranch) {
		t.Errorf("CommitAll on feature: %v", err)
	}
	if err := e.g.RemoveWorktree(ctx, e.repo, wt, RemoveDiscard); !errors.Is(err, ErrNotArborBranch) {
		t.Errorf("Remove on feature: %v", err)
	}
	if err := e.g.Push(ctx, wt, "origin", "arbor/a1"); !errors.Is(err, ErrNotArborBranch) {
		t.Errorf("Push on feature: %v", err)
	}
	if _, err := e.g.PRCreateIn(ctx, wt, "acme/app", "arbor/a1", "main", "t", "b"); !errors.Is(err, ErrNotArborBranch) {
		t.Errorf("PRCreateIn on feature: %v", err)
	}
	// Removal needs a stated reason.
	rawGit(t, wt, "checkout", "-q", "arbor/a1")
	if err := e.g.RemoveWorktree(ctx, e.repo, wt, 0); err == nil {
		t.Error("removal without a reason succeeded")
	}
	if _, err := os.Stat(wt); err != nil {
		t.Error("worktree vanished")
	}
}

// state captures everything a snapshot must leave alone.
type state struct {
	head, status, stash, index string
	files                      map[string]string
}

func capture(t *testing.T, wt string) state {
	t.Helper()
	// status may refresh the index's stat cache, so run it before reading the index.
	status := rawGit(t, wt, "status", "--porcelain", "--ignored", "--untracked-files=all")
	idxPath := rawGit(t, wt, "rev-parse", "--git-path", "index")
	if !filepath.IsAbs(idxPath) {
		idxPath = filepath.Join(wt, idxPath)
	}
	idx, _ := os.ReadFile(idxPath)
	s := state{
		head:   rawGit(t, wt, "rev-parse", "HEAD"),
		status: status,
		stash:  rawGit(t, wt, "stash", "list"),
		index:  string(idx),
		files:  map[string]string{},
	}
	_ = filepath.Walk(wt, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() && !strings.Contains(p, string(filepath.Separator)+".git") {
			b, _ := os.ReadFile(p)
			s.files[p] = string(b)
		}
		return nil
	})
	return s
}

func sameState(t *testing.T, a, b state) {
	t.Helper()
	if a.head != b.head || a.status != b.status || a.stash != b.stash || a.index != b.index {
		t.Fatalf("state changed:\nhead %q -> %q\nstatus %q -> %q\nstash %q -> %q\nindex equal: %v",
			a.head, b.head, a.status, b.status, a.stash, b.stash, a.index == b.index)
	}
	if len(a.files) != len(b.files) {
		t.Fatalf("file set changed: %d -> %d", len(a.files), len(b.files))
	}
	for p, c := range a.files {
		if b.files[p] != c {
			t.Fatalf("file %s changed", p)
		}
	}
}

func TestSnapshotLeavesParentUntouched(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "parent")
	write(t, filepath.Join(wt, "k.txt"), "staged edit\n")
	rawGit(t, wt, "add", "k.txt")
	write(t, filepath.Join(wt, "f.txt"), "a\nUNSTAGED\nc\n")
	write(t, filepath.Join(wt, "new.go"), "package x\n")
	write(t, filepath.Join(wt, "sub", "deep.go"), "package y\n")
	write(t, filepath.Join(wt, "ignored", "junk.txt"), "junk\n")
	write(t, filepath.Join(wt, "debug.log"), "log\n")
	rawGit(t, wt, "stash", "push", "-q", "-m", "mine") // an existing stash must stay
	write(t, filepath.Join(wt, "k.txt"), "staged edit\n")
	rawGit(t, wt, "add", "k.txt")
	write(t, filepath.Join(wt, "f.txt"), "a\nUNSTAGED\nc\n")

	before := capture(t, wt)
	res, err := e.g.Snapshot(ctx, wt, "my parent")
	if err != nil {
		t.Fatal(err)
	}
	sameState(t, before, capture(t, wt))
	if _, err := os.Stat(filepath.Join(e.home, "tmp")); err == nil {
		entries, _ := os.ReadDir(filepath.Join(e.home, "tmp"))
		if len(entries) != 0 {
			t.Errorf("temporary index left behind: %v", entries)
		}
	}

	if res.Clean || res.Commit == before.head {
		t.Fatal("snapshot of a dirty worktree returned HEAD")
	}
	if got := rawGit(t, wt, "log", "-1", "--format=%s", res.Commit); got != "arbor: snapshot of my parent at branch time" {
		t.Errorf("message = %q", got)
	}
	if got := rawGit(t, wt, "rev-list", "--parents", "-n1", res.Commit); got != res.Commit+" "+before.head {
		t.Errorf("parents = %q, want single parent HEAD", got)
	}
	files := rawGit(t, wt, "ls-tree", "-r", "--name-only", res.Commit)
	for _, want := range []string{"new.go", "sub/deep.go", "k.txt", "f.txt"} {
		if !strings.Contains(files, want) {
			t.Errorf("snapshot lacks %s:\n%s", want, files)
		}
	}
	for _, not := range []string{"ignored/junk.txt", "debug.log"} {
		if strings.Contains(files, not) {
			t.Errorf("snapshot holds ignored file %s", not)
		}
	}
	if got := rawGit(t, wt, "show", res.Commit+":f.txt"); got != "a\nUNSTAGED\nc" {
		t.Errorf("f.txt in snapshot = %q", got)
	}

	// A child made from the snapshot has the work, including the new file.
	child, _, err := e.g.CreateWorktree(ctx, e.repo, "p1", "child", res.Commit)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(child, "new.go")) != "package x\n" {
		t.Error("child lacks the untracked file")
	}
}

func TestWorktreesRootSymlinkOutsideHomeRefused(t *testing.T) {
	e := newEnv(t)
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(e.home, "worktrees")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.g.CreateWorktree(ctx, e.repo, "p1", "x", "HEAD"); !errors.Is(err, ErrOutsideHome) {
		t.Fatalf("err = %v, want ErrOutsideHome", err)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Fatal("something was created outside the home")
	}
}

func TestSnapshotCleanReturnsHead(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "clean")
	res, err := e.g.Snapshot(ctx, wt, "p")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Clean || res.Commit != rawGit(t, wt, "rev-parse", "HEAD") {
		t.Fatalf("clean snapshot = %+v", res)
	}
	// Ignored-only changes are still clean.
	write(t, filepath.Join(wt, "ignored", "x"), "x")
	if res, _ = e.g.Snapshot(ctx, wt, "p"); !res.Clean {
		t.Fatal("an ignored file made the snapshot dirty")
	}
}

func TestSnapshotRefusesSecretFiles(t *testing.T) {
	for _, name := range []string{".env", ".env.local", "server.pem", "id_ed25519", "config/credentials.json", ".aws/config", "keys/app.key"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			wt := e.agent(t, "s1")
			write(t, filepath.Join(wt, "ok.go"), "package x\n")
			write(t, filepath.Join(wt, name), "SECRET\n")
			before := capture(t, wt)
			_, err := e.g.Snapshot(ctx, wt, "p")
			if !errors.Is(err, ErrSecretFile) {
				t.Fatalf("err = %v, want ErrSecretFile", err)
			}
			if !strings.Contains(err.Error(), filepath.Base(name)) && !strings.Contains(err.Error(), strings.Split(name, "/")[0]) {
				t.Errorf("the reason does not name the file: %v", err)
			}
			sameState(t, before, capture(t, wt))
			if _, err := e.g.CommitAll(ctx, wt, "m"); !errors.Is(err, ErrSecretFile) {
				t.Errorf("CommitAll err = %v, want ErrSecretFile", err)
			}
		})
	}
	// A secret that is ignored is fine.
	e := newEnv(t)
	wt := e.agent(t, "s2")
	write(t, filepath.Join(wt, ".gitignore"), "ignored/\n.env\n")
	write(t, filepath.Join(wt, ".env"), "SECRET\n")
	res, err := e.g.Snapshot(ctx, wt, "p")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rawGit(t, wt, "ls-tree", "-r", "--name-only", res.Commit), ".env\n") {
		t.Error("ignored .env was snapshotted")
	}
}

func TestSnapshotWarnsAboutLargeUntracked(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "big")
	f, err := os.Create(filepath.Join(wt, "huge.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(60 << 20); err != nil { // sparse: costs no disk
		t.Fatal(err)
	}
	f.Close()
	res, err := e.g.Snapshot(ctx, wt, "p")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "60 MB") {
		t.Fatalf("warnings = %v", res.Warnings)
	}
	// A small one gives none.
	small := e.agent(t, "small")
	write(t, filepath.Join(small, "a.txt"), "a")
	if res, _ = e.g.Snapshot(ctx, small, "p"); len(res.Warnings) != 0 {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

func TestHardeningBlocksRepoPrograms(t *testing.T) {
	e := newEnv(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "run.sh")
	write(t, script, "#!/bin/sh\ntouch "+marker+"\ncat\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, e.repo, "config", "filter.evil.clean", script)
	rawGit(t, e.repo, "config", "filter.evil.smudge", script)
	rawGit(t, e.repo, "config", "core.fsmonitor", script)
	rawGit(t, e.repo, "config", "core.hooksPath", filepath.Dir(script))
	rawGit(t, e.repo, "config", "diff.external", script)
	rawGit(t, e.repo, "config", "diff.evil.textconv", script)
	write(t, filepath.Join(e.repo, ".gitattributes"), "*.txt filter=evil diff=evil\n")
	rawGit(t, e.repo, "add", ".gitattributes")
	rawGit(t, e.repo, "-c", "filter.evil.clean=cat", "commit", "-q", "-m", "attrs")
	_ = os.Remove(marker)

	wt := e.agent(t, "h1")
	_ = os.Remove(marker)
	write(t, filepath.Join(wt, "f.txt"), "changed\n")
	write(t, filepath.Join(wt, "n.txt"), "new\n")
	if _, err := e.g.Snapshot(ctx, wt, "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.Diff(ctx, wt, "HEAD", 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.g.DiffStat(ctx, wt, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.CommitAll(ctx, wt, "m"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a program named in the repository's configuration ran")
	}
}

func TestDiffAndStat(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "d1")
	base := rawGit(t, wt, "rev-parse", "HEAD")
	commitIn(t, wt, "k.txt", "keep\nmore\n")
	write(t, filepath.Join(wt, "f.txt"), "a\nB\nc\n")
	write(t, filepath.Join(wt, "new.go"), "package x\n")
	write(t, filepath.Join(wt, "pic.bin"), "\x00\x01\x02binary")
	write(t, filepath.Join(wt, "esc.txt"), "x\x1b[31mred\x1b[0m\n")
	write(t, filepath.Join(wt, "ignored", "z"), "z")
	before := capture(t, wt)

	d, err := e.g.Diff(ctx, wt, base, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"+more", "-b", "+B", "+package x", "new.go"} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("diff lacks %q:\n%s", want, d.Text)
		}
	}
	if strings.Contains(d.Text, "ignored/z") || strings.Contains(d.Text, "\x1b") {
		t.Errorf("diff has an ignored file or an escape character:\n%q", d.Text)
	}
	if d.Truncated {
		t.Error("small diff reported truncated")
	}
	sameState(t, before, capture(t, wt))

	stats, trunc, err := e.g.DiffStat(ctx, wt, base)
	if err != nil || trunc {
		t.Fatalf("stat: %v %v", err, trunc)
	}
	got := map[string]FileStat{}
	for _, s := range stats {
		got[s.Path] = s
	}
	if s := got["k.txt"]; s.Added != 1 || s.Deleted != 0 {
		t.Errorf("k.txt = %+v", s)
	}
	if s := got["f.txt"]; s.Added != 1 || s.Deleted != 1 {
		t.Errorf("f.txt = %+v", s)
	}
	if s := got["new.go"]; s.Added != 1 {
		t.Errorf("new.go = %+v", s)
	}
	if !got["pic.bin"].Binary {
		t.Errorf("pic.bin = %+v", got["pic.bin"])
	}
	sameState(t, before, capture(t, wt))

	// The cap.
	write(t, filepath.Join(wt, "big.txt"), strings.Repeat("line of text\n", 5000))
	d, err = e.g.Diff(ctx, wt, base, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Truncated || len(d.Text) > 1000 {
		t.Errorf("cap: truncated=%v len=%d", d.Truncated, len(d.Text))
	}
	if _, err := e.g.Diff(ctx, wt, "--output=/tmp/x", 0); err == nil {
		t.Error("an option as the base was accepted")
	}
	if _, err := e.g.Diff(ctx, wt, "nosuchbranch", 0); err == nil {
		t.Error("a missing base was accepted")
	}
}

func TestDiffRunsNoExternalProgram(t *testing.T) {
	e := newEnv(t)
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "d.sh")
	write(t, script, "#!/bin/sh\ntouch "+marker+"\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, e.repo, "config", "diff.external", script)
	wt := e.agent(t, "d2")
	write(t, filepath.Join(wt, "f.txt"), "different\n")
	d, err := e.g.Diff(ctx, wt, "HEAD", 0)
	if err != nil || !strings.Contains(d.Text, "+different") {
		t.Fatalf("diff = %v, %v", d, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the external diff program ran")
	}
	t.Setenv("GIT_EXTERNAL_DIFF", script) // also stripped from git's environment
	if _, err := e.g.Diff(ctx, wt, "HEAD", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("GIT_EXTERNAL_DIFF ran")
	}
}

func TestCommitAll(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "c1")
	res, err := e.g.CommitAll(ctx, wt, "arbor: pause")
	if err != nil || res.Changed {
		t.Fatalf("nothing to commit: %+v %v", res, err)
	}
	write(t, filepath.Join(wt, "new.go"), "package x\n")
	write(t, filepath.Join(wt, "f.txt"), "changed\n")
	write(t, filepath.Join(wt, "ignored", "q"), "q")
	res, err = e.g.CommitAll(ctx, wt, "arbor: pause")
	if err != nil || !res.Changed {
		t.Fatalf("commit: %+v %v", res, err)
	}
	if got := rawGit(t, wt, "log", "-1", "--format=%s"); got != "arbor: pause" {
		t.Errorf("subject = %q", got)
	}
	if res.Commit != rawGit(t, wt, "rev-parse", "HEAD") {
		t.Error("returned commit is not HEAD")
	}
	if rawGit(t, wt, "status", "--porcelain") != "" {
		t.Error("worktree not clean after commit")
	}
	if !strings.Contains(rawGit(t, wt, "show", "--name-only", "--format=", "HEAD"), "new.go") {
		t.Error("new file not committed")
	}
	if _, err := e.g.CommitAll(ctx, wt, "  "); err == nil {
		t.Error("empty message accepted")
	}
	// The user's own branch in the repo was not touched.
	if rawGit(t, e.repo, "log", "--oneline", "main") != rawGit(t, e.repo, "log", "--oneline", "main") || strings.Contains(rawGit(t, e.repo, "log", "--format=%s", "main"), "pause") {
		t.Error("main changed")
	}
}

func TestCommitAllHooksDoNotRun(t *testing.T) {
	e := newEnv(t)
	marker := filepath.Join(t.TempDir(), "ran")
	hooks := t.TempDir()
	write(t, filepath.Join(hooks, "pre-commit"), "#!/bin/sh\ntouch "+marker+"\nexit 1\n")
	if err := os.Chmod(filepath.Join(hooks, "pre-commit"), 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, e.repo, "config", "core.hooksPath", hooks)
	wt := e.agent(t, "hk")
	write(t, filepath.Join(wt, "a.txt"), "a")
	if res, err := e.g.CommitAll(ctx, wt, "m"); err != nil || !res.Changed {
		t.Fatalf("commit: %+v %v", res, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a hook ran")
	}
}

func TestDryMerge(t *testing.T) {
	e := newEnv(t)
	a := e.agent(t, "a")
	b := e.agent(t, "b")
	commitIn(t, a, "a.txt", "from a\n")
	commitIn(t, b, "b.txt", "from b\n")
	snap := func() string {
		return rawGit(t, e.repo, "for-each-ref") + "|" + rawGit(t, e.repo, "status", "--porcelain") + "|" + rawGit(t, a, "status", "--porcelain") + rawGit(t, a, "rev-parse", "HEAD")
	}
	before := snap()
	res, err := e.g.DryMerge(ctx, a, "arbor/a", "arbor/b")
	if err != nil || !res.Clean || len(res.Conflicts) != 0 {
		t.Fatalf("clean case: %+v %v", res, err)
	}
	if snap() != before {
		t.Fatal("dry merge changed the repository")
	}

	commitIn(t, a, "c.txt", "a version\n")
	commitIn(t, b, "c.txt", "b version\n")
	before = snap()
	res, err = e.g.DryMerge(ctx, e.repo, "arbor/a", "arbor/b")
	if err != nil || res.Clean || len(res.Conflicts) != 1 || res.Conflicts[0] != "c.txt" {
		t.Fatalf("conflict case: %+v %v", res, err)
	}
	if snap() != before {
		t.Fatal("dry merge with conflicts changed the repository")
	}
	if _, err := e.g.DryMerge(ctx, e.repo, "nosuchbranch", "arbor/b"); err == nil {
		t.Error("missing target accepted")
	}
	if _, err := e.g.DryMerge(ctx, e.repo, "arbor/a", "arbor/missing"); err == nil {
		t.Error("missing source accepted")
	}
}

func TestMergeInto(t *testing.T) {
	e := newEnv(t)
	parent := e.agent(t, "parent")
	child := e.agent(t, "child")
	commitIn(t, child, "child.txt", "child work\n")

	// Dirty target: refused, nothing changed.
	write(t, filepath.Join(parent, "scratch.txt"), "wip")
	head := rawGit(t, parent, "rev-parse", "HEAD")
	if _, err := e.g.MergeInto(ctx, parent, rawGit(t, parent, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m"); !errors.Is(err, ErrDirty) {
		t.Fatalf("dirty target: %v", err)
	}
	if rawGit(t, parent, "rev-parse", "HEAD") != head {
		t.Fatal("HEAD moved on a refused merge")
	}
	rawGit(t, parent, "checkout", "-q", "--detach")
	if _, err := e.g.MergeInto(ctx, parent, rawGit(t, parent, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m"); err == nil || errors.Is(err, ErrDirty) {
		t.Fatalf("detached target: %v", err)
	}
	rawGit(t, parent, "checkout", "-q", "arbor/parent")
	_ = os.Remove(filepath.Join(parent, "scratch.txt"))

	// Conflict: refused, nothing changed.
	commitIn(t, parent, "x.txt", "parent x\n")
	commitIn(t, child, "x.txt", "child x\n")
	head = rawGit(t, parent, "rev-parse", "HEAD")
	if _, err := e.g.MergeInto(ctx, parent, rawGit(t, parent, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m"); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if rawGit(t, parent, "rev-parse", "HEAD") != head || rawGit(t, parent, "status", "--porcelain") != "" {
		t.Fatal("a conflicting merge changed the target")
	}

	// Clean merge with --no-ff.
	rawGit(t, child, "reset", "-q", "--hard", "HEAD~1") // drop the conflicting commit
	sha, err := e.g.MergeInto(ctx, parent, rawGit(t, parent, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "Fold: child work\n\nsummary")
	if err != nil {
		t.Fatal(err)
	}
	if sha != rawGit(t, parent, "rev-parse", "HEAD") {
		t.Error("returned id is not HEAD")
	}
	if n := len(strings.Fields(rawGit(t, parent, "rev-list", "--parents", "-n1", "HEAD"))); n != 3 {
		t.Errorf("merge commit has %d fields, want a two-parent commit", n)
	}
	if got := rawGit(t, parent, "log", "-1", "--format=%s", "HEAD"); got != "Fold: child work" {
		t.Errorf("subject = %q", got)
	}
	if readFile(t, filepath.Join(parent, "child.txt")) != "child work\n" {
		t.Error("child's file is missing in the parent")
	}

	// Into the user's own checkout (the one allowed place outside the home).
	rawGit(t, e.repo, "branch", "-q", "--no-track", "scratchbase", "main")
	if _, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "to base"); err != nil {
		t.Fatalf("merge into the project checkout: %v", err)
	}
	if rawGit(t, e.repo, "branch", "--show-current") != "main" {
		t.Error("project checkout left its branch")
	}
}

func TestMergeRefusesCustomMergeDriver(t *testing.T) {
	e := newEnv(t)
	child := e.agent(t, "child")
	commitIn(t, child, "c.txt", "c\n")
	rawGit(t, e.repo, "config", "merge.evil.driver", "touch /nonexistent/x %O %A %B")
	if _, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/child", tip(t, e.repo, "arbor/child"), "m"); err == nil || !strings.Contains(err.Error(), "merge driver") {
		t.Fatalf("err = %v", err)
	}
	if _, err := e.g.DryMerge(ctx, e.repo, "main", "arbor/child"); err == nil {
		t.Fatal("dry merge ran with a custom merge driver")
	}
}

func TestWorktreeLifecycle(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "life")
	write(t, filepath.Join(wt, "ignored", "node.js"), "x")
	write(t, filepath.Join(wt, "debug.log"), "x")
	write(t, filepath.Join(wt, "new.go"), "package x\n")

	rep, err := e.g.IgnoredFiles(ctx, wt)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 2 || strings.Join(rep.Entries, ",") != "debug.log,ignored/" {
		t.Fatalf("ignored = %+v", rep)
	}

	// Plain removal refuses a dirty worktree (no --force).
	if err := e.g.RemoveWorktree(ctx, e.repo, wt, RemoveAfterFold); err == nil {
		t.Fatal("removed a worktree holding untracked files")
	}
	if _, err := os.Stat(filepath.Join(wt, "new.go")); err != nil {
		t.Fatal("refused removal still deleted files")
	}
	if _, err := e.g.CommitAll(ctx, wt, "arbor: pause"); err != nil {
		t.Fatal(err)
	}
	if err := e.g.RemoveWorktree(ctx, e.repo, wt, RemoveAfterFold); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); err == nil {
		t.Fatal("worktree folder still there")
	}
	if rawGit(t, e.repo, "branch", "--list", "arbor/life") == "" {
		t.Fatal("branch was deleted with the worktree")
	}

	// Re-add at the same path from the branch.
	if err := e.g.AddWorktree(ctx, e.repo, wt, "arbor/life"); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(wt, "new.go")) != "package x\n" {
		t.Error("committed file missing after re-add")
	}
	if err := e.g.AddWorktree(ctx, e.repo, wt, "arbor/life"); err == nil {
		t.Error("re-adding over an existing folder succeeded")
	}
	if err := e.g.AddWorktree(ctx, e.repo, filepath.Join(e.home, "worktrees", "p1", "other"), "arbor/nope"); err == nil {
		t.Error("adding a missing branch succeeded")
	}
}

func TestDeleteBranch(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "del")
	commitIn(t, wt, "d.txt", "d\n")
	// Not merged yet: refused (and the checked-out branch cannot go either).
	if err := e.g.RemoveWorktree(ctx, e.repo, wt, RemoveDiscard); err != nil {
		t.Fatal(err)
	}
	if err := e.g.DeleteBranch(ctx, e.repo, "arbor/del", "main", ""); err == nil {
		t.Fatal("deleted an unmerged branch")
	}
	if rawGit(t, e.repo, "branch", "--list", "arbor/del") == "" {
		t.Fatal("branch gone")
	}
	if _, err := e.g.MergeInto(ctx, e.repo, rawGit(t, e.repo, "rev-parse", "--abbrev-ref", "HEAD"), "arbor/del", tip(t, e.repo, "arbor/del"), "m"); err != nil {
		t.Fatal(err)
	}
	if err := e.g.DeleteBranch(ctx, e.repo, "arbor/del", "main", ""); err != nil {
		t.Fatal(err)
	}
	if rawGit(t, e.repo, "branch", "--list", "arbor/del") != "" {
		t.Fatal("branch still there")
	}
	// main is not an arbor branch.
	if err := e.g.DeleteBranch(ctx, e.repo, "main", "main", ""); !errors.Is(err, ErrNotArborBranch) {
		t.Fatalf("err = %v", err)
	}
}

func TestPush(t *testing.T) {
	e := newEnv(t)
	remote := filepath.Join(t.TempDir(), "remote.git")
	rawGit(t, t.TempDir(), "init", "-q", "--bare", remote)
	rawGit(t, e.repo, "remote", "add", "origin", remote)
	wt := e.agent(t, "push")
	commitIn(t, wt, "p.txt", "p\n")
	if err := e.g.Push(ctx, wt, "origin", "arbor/push"); err != nil {
		t.Fatal(err)
	}
	if rawGit(t, remote, "rev-parse", "refs/heads/arbor/push") != rawGit(t, wt, "rev-parse", "HEAD") {
		t.Fatal("remote branch does not match")
	}
	if got := rawGit(t, remote, "for-each-ref", "--format=%(refname)"); got != "refs/heads/arbor/push" {
		t.Fatalf("remote refs = %q, want only the one branch", got)
	}
	// Never forced: after the remote moves ahead of us, our push is rejected.
	other := t.TempDir()
	rawGit(t, other, "clone", "-q", remote, "c")
	c := filepath.Join(other, "c")
	rawGit(t, c, "config", "user.name", "T")
	rawGit(t, c, "config", "user.email", "t@example.com")
	rawGit(t, c, "checkout", "-q", "arbor/push")
	commitIn(t, c, "remote.txt", "r\n")
	rawGit(t, c, "push", "-q", "origin", "arbor/push")
	remoteTip := rawGit(t, remote, "rev-parse", "refs/heads/arbor/push")
	rawGit(t, wt, "reset", "-q", "--hard", "HEAD~1")
	commitIn(t, wt, "diverge.txt", "d\n")
	if err := e.g.Push(ctx, wt, "origin", "arbor/push"); err == nil {
		t.Fatal("a non-fast-forward push succeeded")
	}
	if rawGit(t, remote, "rev-parse", "refs/heads/arbor/push") != remoteTip {
		t.Fatal("remote branch was overwritten")
	}
	// Bad remotes.
	for _, r := range []string{"--force", "origin;x", "nope", ""} {
		if err := e.g.Push(ctx, wt, r, "arbor/push"); err == nil {
			t.Errorf("remote %q accepted", r)
		}
	}
	if err := e.g.Push(ctx, wt, "origin", "arbor/other"); err == nil {
		t.Error("pushing a branch the worktree is not on succeeded")
	}
}

func TestPRCreateInRefusesBadInput(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "pr")
	for _, bad := range []string{"--web", "a..b", "", "x y"} {
		if _, err := e.g.PRCreateIn(ctx, wt, "acme/app", "arbor/pr", bad, "t", "b"); err == nil {
			t.Errorf("base %q accepted", bad)
		}
	}
	if _, err := e.g.PRCreateIn(ctx, wt, "acme/app", "arbor/pr", "main", " ", "b"); err == nil {
		t.Error("empty title accepted")
	}
	// No gh at all.
	onlyGit := t.TempDir()
	gitPath, _ := exec.LookPath("git")
	if err := os.Symlink(gitPath, filepath.Join(onlyGit, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", onlyGit)
	if _, err := e.g.PRCreateIn(ctx, wt, "acme/app", "arbor/pr", "main", "t", "b"); !errors.Is(err, ErrNoGH) {
		t.Fatalf("err = %v, want ErrNoGH", err)
	}
}

func TestGitEnvStripsKeysAndGitVars(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-x")
	t.Setenv("GIT_SSH_COMMAND", "evil")
	var buf bytes.Buffer
	for _, kv := range gitEnv() {
		buf.WriteString(kv + "\n")
	}
	if strings.Contains(buf.String(), "sk-x") || strings.Contains(buf.String(), "GIT_SSH_COMMAND") {
		t.Fatal("environment not stripped")
	}
}

func tip(t *testing.T, repo, branch string) string {
	t.Helper()
	return rawGit(t, repo, "rev-parse", "refs/heads/"+branch)
}

func TestSnapshotRepoLeavesUserCheckoutUntouched(t *testing.T) {
	e := newEnv(t)
	write(t, filepath.Join(e.repo, "k.txt"), "staged edit\n")
	rawGit(t, e.repo, "add", "k.txt")
	write(t, filepath.Join(e.repo, "f.txt"), "a\nUNSTAGED\nc\n")
	write(t, filepath.Join(e.repo, "new.go"), "package x\n")
	rawGit(t, e.repo, "stash", "push", "-q", "-m", "mine", "--", "f.txt")
	write(t, filepath.Join(e.repo, "f.txt"), "a\nUNSTAGED2\nc\n")
	before := capture(t, e.repo)
	res, err := e.g.SnapshotRepo(ctx, e.repo, "parent")
	if err != nil {
		t.Fatal(err)
	}
	sameState(t, before, capture(t, e.repo))
	if res.Clean || res.At.IsZero() {
		t.Fatalf("result = %+v", res)
	}
	if got := rawGit(t, e.repo, "show", res.Commit+":f.txt"); !strings.Contains(got, "UNSTAGED2") {
		t.Errorf("snapshot missed the unstaged edit: %q", got)
	}
	if rawGit(t, e.repo, "show", res.Commit+":new.go") == "" {
		t.Error("snapshot missed the untracked file")
	}
	if rawGit(t, e.repo, "rev-parse", res.Commit+"^") != before.head {
		t.Error("snapshot is not on top of HEAD")
	}
}

func TestSnapshotRepoRefusals(t *testing.T) {
	e := newEnv(t)
	sub := filepath.Join(e.repo, "sub")
	write(t, filepath.Join(sub, "x.go"), "package x\n")
	bare := filepath.Join(t.TempDir(), "bare.git")
	rawGit(t, e.repo, "clone", "-q", "--bare", e.repo, bare)
	wt := e.agent(t, "w1")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(wt, link); err != nil {
		t.Fatal(err)
	}
	notRepo := t.TempDir()
	for name, p := range map[string]string{
		"subfolder":   sub,
		"bare":        bare,
		"not a repo":  notRepo,
		"arbor wt":    wt,
		"symlink wt":  link,
		"relative":    "repo",
		"missing dir": filepath.Join(e.repo, "nope"),
	} {
		if _, err := e.g.SnapshotRepo(ctx, p, "p"); err == nil {
			t.Errorf("%s: expected a refusal", name)
		}
	}
	if _, err := e.g.SnapshotRepo(ctx, wt, "p"); !errors.Is(err, ErrOutsideHome) {
		t.Errorf("arbor worktree err = %v, want ErrOutsideHome", err)
	}
	// checkWorktree stays strict: Snapshot still refuses the repo itself.
	if _, err := e.g.Snapshot(ctx, e.repo, "p"); !errors.Is(err, ErrOutsideHome) {
		t.Errorf("Snapshot(repo) err = %v", err)
	}
}

func TestSnapshotRepoRefusesSecretAndCleanIsHead(t *testing.T) {
	e := newEnv(t)
	res, err := e.g.SnapshotRepo(ctx, e.repo, "p")
	if err != nil || !res.Clean || res.Commit != rawGit(t, e.repo, "rev-parse", "HEAD") {
		t.Fatalf("clean = %+v, %v", res, err)
	}
	write(t, filepath.Join(e.repo, ".env"), "SECRET\n")
	if _, err := e.g.SnapshotRepo(ctx, e.repo, "p"); !errors.Is(err, ErrSecretFile) {
		t.Fatalf("err = %v, want ErrSecretFile", err)
	}
}

func TestDeleteUnstartedBranchOnlyDeletesAnUntouchedArborBranch(t *testing.T) {
	e := newEnv(t)
	head := rawGit(t, e.repo, "rev-parse", "HEAD")
	wt := e.agent(t, "u1")
	if err := e.g.DeleteUnstartedBranch(ctx, e.repo, "arbor/u1", head); err == nil {
		t.Fatal("deleted a branch that is checked out in a worktree")
	}
	if err := e.g.RemoveWorktree(ctx, e.repo, wt, RemoveDiscard); err != nil {
		t.Fatal(err)
	}
	if err := e.g.DeleteUnstartedBranch(ctx, e.repo, "arbor/u1", head); err != nil {
		t.Fatal(err)
	}
	if out := rawGit(t, e.repo, "branch", "--list", "arbor/u1"); out != "" {
		t.Errorf("branch still there: %q", out)
	}
	// A branch with work on it, a non-arbor branch and a wrong tip are refused.
	wt2 := e.agent(t, "u2")
	commitIn(t, wt2, "x.txt", "work")
	if err := e.g.RemoveWorktree(ctx, e.repo, wt2, RemoveDiscard); err != nil {
		t.Fatal(err)
	}
	if err := e.g.DeleteUnstartedBranch(ctx, e.repo, "arbor/u2", head); err == nil {
		t.Error("deleted a branch that has its own commits")
	}
	if err := e.g.DeleteUnstartedBranch(ctx, e.repo, "main", head); !errors.Is(err, ErrNotArborBranch) {
		t.Errorf("main: err = %v", err)
	}
}

func TestMergeBaseIgnoresWhatTheBaseDidAfterTheFork(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "mb1")
	fork := rawGit(t, wt, "rev-parse", "HEAD")
	commitIn(t, wt, "agent.txt", "agent work\n")
	commitIn(t, e.repo, "later.txt", "base moved on\n") // main moves after the fork
	mb, err := e.g.MergeBase(ctx, wt, "main")
	if err != nil || mb != fork {
		t.Fatalf("merge base = %q, %v; want the fork %q", mb, err, fork)
	}
	d, err := e.g.Diff(ctx, wt, mb, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Text, "+agent work") || strings.Contains(d.Text, "later.txt") {
		t.Errorf("diff from the merge base:\n%s", d.Text)
	}
	// Against the base tip the base's newer file would show up, reversed.
	if tip, err := e.g.Diff(ctx, wt, "main", 0); err != nil || !strings.Contains(tip.Text, "later.txt") {
		t.Errorf("sanity: the tip diff should mention later.txt (%v)", err)
	}
	for _, bad := range []string{"--output=/tmp/x", "nosuch"} {
		if _, err := e.g.MergeBase(ctx, wt, bad); err == nil {
			t.Errorf("MergeBase accepted %q", bad)
		}
	}
	if _, err := e.g.MergeBase(ctx, e.repo, "main"); err == nil {
		t.Error("MergeBase ran outside the worktrees folder")
	}
}

func TestDiffSeesASameSizeEditMadeInTheSameSecond(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "racy")
	base := rawGit(t, wt, "rev-parse", "HEAD")
	rawGit(t, wt, "config", "core.trustctime", "false")
	f := filepath.Join(wt, "f.txt")
	info, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	mtime := info.ModTime().Truncate(time.Second)
	// Make the index "as new as" the file, as when both were written in the
	// same second, then edit the file keeping its size and its mtime.
	idx := filepath.Join(rawGit(t, wt, "rev-parse", "--absolute-git-dir"), "index")
	for _, p := range []string{idx, f} {
		if err := os.Chtimes(p, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	rawGit(t, wt, "update-index", "--refresh") // the entry now records exactly this mtime
	if err := os.Chtimes(idx, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	write(t, f, "a\nX\nc\n") // same size as "a\nb\nc\n"
	if err := os.Chtimes(f, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	d, err := e.g.Diff(ctx, wt, base, 0)
	if err != nil || !strings.Contains(d.Text, "+X") {
		t.Fatalf("a same-size edit in the same second was missed (%v):\n%s", err, d.Text)
	}
	stats, _, err := e.g.DiffStat(ctx, wt, base)
	if err != nil || len(stats) != 1 || stats[0].Path != "f.txt" {
		t.Errorf("stat missed it: %+v %v", stats, err)
	}
}
