package gitwork

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var _ interface {
	ListTurnRefs() ([]string, error)
	DeleteTurnRefs(refs []string) error
	HasRecord(commit string) (bool, error)
} = (*TurnStore)(nil)

func TestTurnStoreOpenAndRefusals(t *testing.T) {
	e := newTurnEnv(t)
	dir := filepath.Join(e.g.Home(), "turns", "r1.git")
	if e.ts.dir != dir {
		t.Fatalf("store at %q", e.ts.dir)
	}
	if got := rawGit(t, dir, "rev-parse", "--is-bare-repository"); got != "true" {
		t.Fatalf("store is not bare: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "objects", "info", "alternates")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store has an alternates file: %v", err)
	}
	if _, err := e.g.OpenTurnStore(ctx, "r1", e.repo); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	for _, bad := range []string{"../x", "a/b", "", "-x"} {
		if _, err := e.g.OpenTurnStore(ctx, bad, e.repo); err == nil {
			t.Errorf("repository id %q accepted", bad)
		}
	}
	if _, err := e.g.OpenTurnStore(ctx, "r2", t.TempDir()); !errors.Is(err, ErrTurnsNotGit) {
		t.Fatalf("store for a plain folder: %v", err)
	}
	other := filepath.Join(t.TempDir(), "sha256")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	rawGit(t, other, "init", "-q", "--object-format=sha256")
	if _, err := e.g.OpenTurnStore(ctx, "r1", other); err == nil {
		t.Fatal("a sha1 store opened for a sha256 repository")
	}
	write(t, filepath.Join(dir, "objects", "info", "alternates"), filepath.Join(e.repo, ".git", "objects")+"\n")
	if _, err := e.g.OpenTurnStore(ctx, "r1", e.repo); err == nil {
		t.Fatal("a store with an alternates file opened")
	}
}

func TestTurnRefs(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "one\n")
	c1 := e.capture(t, base)
	write(t, filepath.Join(e.repo, "f.txt"), "two\n")
	c2 := e.capture(t, c1.Base)
	r1, r2 := TurnRefName(e.repo, 1), TurnRefName(e.repo, 2)
	if !strings.HasPrefix(r1, "refs/turns/") || !strings.HasSuffix(r1, "/1") || TurnRefName(e.repo+"/.", 1) != r1 {
		t.Fatalf("ref name %q", r1)
	}
	for _, x := range []struct{ ref, rec string }{{r1, c1.Record}, {r2, c2.Record}} {
		if err := e.ts.UpdateTurnRef(ctx, x.ref, x.rec); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.ts.UpdateTurnRef(ctx, r1, c2.Record); err == nil {
		t.Fatal("an existing turn ref was moved")
	}
	if err := e.ts.UpdateTurnRef(ctx, "refs/heads/main", c1.Record); err == nil {
		t.Fatal("a ref outside refs/turns was written")
	}
	refs, err := e.ts.ListTurnRefs()
	if err != nil || strings.Join(refs, " ") != r1+" "+r2 {
		t.Fatalf("refs = %v, %v", refs, err)
	}
	for _, rec := range []string{c1.Record, c2.Record} {
		if ok, err := e.ts.HasRecord(rec); !ok || err != nil {
			t.Fatalf("HasRecord(%s) = %v, %v", rec, ok, err)
		}
	}
	missing := strings.Repeat("1", len(c1.Record))
	if ok, err := e.ts.HasRecord(missing); ok || err != nil {
		t.Fatalf("HasRecord(missing) = %v, %v", ok, err)
	}
	if _, err := e.ts.HasRecord("HEAD"); err == nil {
		t.Fatal("HasRecord took a name")
	}
	if err := e.ts.DeleteTurnRefs([]string{r1, "refs/heads/main"}); err == nil {
		t.Fatal("deleting a ref outside refs/turns was accepted")
	}
	if err := e.ts.DeleteTurnRefs([]string{r1}); err != nil {
		t.Fatal(err)
	}
	if refs, _ := e.ts.ListTurnRefs(); strings.Join(refs, " ") != r2 {
		t.Fatalf("after delete refs = %v", refs)
	}
	if err := e.ts.DeleteTurnRefs(nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(e.ts.dir, "HEAD")); err != nil {
		t.Fatal(err)
	}
	if ok, err := e.ts.HasRecord(c1.Record); ok || err == nil {
		t.Fatalf("HasRecord on a broken store = %v, %v; want an error", ok, err)
	}
}

func TestDiffTurnPatchAndStat(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "a\nB\nc\n")
	write(t, filepath.Join(e.repo, "new.txt"), "x\x1b[31m\ny\n")
	if err := os.Remove(filepath.Join(e.repo, "k.txt")); err != nil {
		t.Fatal(err)
	}
	c := e.capture(t, base)
	d, err := e.ts.DiffTurn(ctx, c.Record, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("turn patch:\n%s", d.Text)
	for _, want := range []string{"diff --git a/f.txt b/f.txt", "-b\n+B", "new file mode 100644", "deleted file mode 100644", "+x[31m"} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("patch lacks %q", want)
		}
	}
	if strings.Contains(d.Text, "\x1b") || d.Truncated {
		t.Fatalf("patch not cleaned or cut: %q", d.Text)
	}
	stats, cut, err := e.ts.DiffTurnStat(ctx, c.Record)
	if err != nil || cut {
		t.Fatal(err, cut)
	}
	got := map[string][2]int{}
	for _, s := range stats {
		got[s.Path] = [2]int{s.Added, s.Deleted}
	}
	want := map[string][2]int{"f.txt": {1, 1}, "k.txt": {0, 1}, "new.txt": {2, 0}}
	if len(got) != 3 || got["f.txt"] != want["f.txt"] || got["k.txt"] != want["k.txt"] || got["new.txt"] != want["new.txt"] {
		t.Fatalf("stat = %v", got)
	}
	small, err := e.ts.DiffTurn(ctx, c.Record, 40)
	if err != nil || !small.Truncated || len(small.Text) > 40 {
		t.Fatalf("capped diff: %v %+v", err, small)
	}
	empty := e.capture(t, c.Base)
	if d, err := e.ts.DiffTurn(ctx, empty.Record, 0); err != nil || d.Text != "" {
		t.Fatalf("empty turn diff = %q, %v", d.Text, err)
	}
	if _, err := e.ts.DiffTurn(ctx, strings.Repeat("2", 40), 0); err == nil {
		t.Fatal("diff of a missing record")
	}
}

func TestTurnsSurviveSourceGC(t *testing.T) {
	e := newTurnEnv(t)
	initial := rawGit(t, e.repo, "rev-parse", "HEAD")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "v2\n")
	c1 := e.capture(t, base)
	commitIn(t, e.repo, "f.txt", "v2\n")
	commitIn(t, e.repo, "f.txt", "v3\n")
	commitIn(t, e.repo, "only.txt", "committed only\n")
	c2 := e.capture(t, c1.Base)
	v3 := rawGit(t, e.repo, "rev-parse", "HEAD:f.txt")
	only := rawGit(t, e.repo, "rev-parse", "HEAD:only.txt")
	if err := os.Remove(filepath.Join(e.repo, "only.txt")); err != nil {
		t.Fatal(err)
	}
	c3 := e.capture(t, c2.Base)
	records := []string{c1.Record, c2.Record, c3.Record}
	for i, rec := range records {
		if err := e.ts.UpdateTurnRef(ctx, TurnRefName(e.repo, i+1), rec); err != nil {
			t.Fatal(err)
		}
	}
	rawGit(t, e.repo, "reset", "-q", "--hard", initial)
	rawGit(t, e.repo, "reflog", "expire", "--expire=now", "--all")
	rawGit(t, e.repo, "gc", "-q", "--prune=now")
	for _, id := range []string{v3, only} {
		if err := runQuiet(e.repo, "cat-file", "-e", id); err == nil {
			t.Fatalf("the source still has %s; the test proves nothing", id)
		}
	}
	wants := []string{"+v2", "+v3", "-committed only"}
	for i, rec := range records {
		if ok, err := e.ts.HasRecord(rec); !ok || err != nil {
			t.Fatalf("record %d gone: %v %v", i+1, ok, err)
		}
		d, err := e.ts.DiffTurn(ctx, rec, 0)
		if err != nil {
			t.Fatalf("turn %d after source gc: %v", i+1, err)
		}
		if !strings.Contains(d.Text, wants[i]) {
			t.Fatalf("turn %d diff lacks %q:\n%s", i+1, wants[i], d.Text)
		}
	}
}

func TestTurnStoreGCLeavesSourceUntouched(t *testing.T) {
	e := newTurnEnv(t)
	rawGit(t, e.repo, "gc", "-q")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "kept\n")
	kept := e.capture(t, base)
	if err := e.ts.UpdateTurnRef(ctx, TurnRefName(e.repo, 1), kept.Record); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(e.repo, "f.txt"), "dropped\n")
	dropped := e.capture(t, kept.Base)
	before := gitDirDigest(t, e.repo)
	if err := e.ts.GC(ctx); err != nil {
		t.Fatal(err)
	}
	sameDigest(t, "store gc", before, gitDirDigest(t, e.repo))
	if ok, _ := e.ts.HasRecord(dropped.Record); ok {
		t.Fatal("a record no ref reaches survived the store gc")
	}
	if ok, _ := e.ts.HasRecord(kept.Record); !ok {
		t.Fatal("a referenced record was pruned")
	}
	d, err := e.ts.DiffTurn(ctx, kept.Record, 0)
	if err != nil || !strings.Contains(d.Text, "+kept") {
		t.Fatalf("kept turn after store gc: %v %+v", err, d)
	}
	if loose := rawGit(t, e.ts.dir, "count-objects"); !strings.HasPrefix(loose, "0 objects") {
		t.Fatalf("store not repacked: %s", loose)
	}
	if _, err := e.ts.Capture(ctx, e.repo, dropped.Base); !errors.Is(err, ErrTurnsBaseGone) {
		t.Fatalf("capture from a pruned base: %v", err)
	}
	fresh := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "after gc\n")
	if c := e.capture(t, fresh); !strings.Contains(changedPaths(c), "f.txt") {
		t.Fatalf("capture after a new baseline: %+v", c.Changes)
	}
}

func runQuiet(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	return cmd.Run()
}
