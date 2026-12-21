package gitwork

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func indexPath(t *testing.T, dir string) string {
	t.Helper()
	p := strings.TrimSpace(rawGit(t, dir, "rev-parse", "--git-path", "index"))
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return p
}

func TestSnapshotFailsWhenTheIndexCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root")
	}
	e := newEnv(t)
	wt := e.agent(t, "ti1")
	write(t, filepath.Join(wt, "new.txt"), "n\n")
	idx := indexPath(t, wt)
	if err := os.Chmod(idx, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(idx, 0o600) })
	if res, err := e.g.Snapshot(ctx, wt, "p"); err == nil {
		t.Fatalf("snapshot succeeded with an unreadable index: %+v", res)
	}
}

func TestTempIndexFailsWhenTheIndexCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions do not stop root")
	}
	e := newEnv(t)
	wt := e.agent(t, "ti3")
	idx := indexPath(t, wt)
	s, err := e.g.open(ctx, wt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(idx, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(idx, 0o600) })
	if p, cleanup, err := s.tempIndex(ctx); err == nil {
		cleanup()
		t.Fatalf("tempIndex returned %s for an unreadable index", p)
	}
}

func TestTempIndexGivesAnEmptyIndexWhenTheIndexIsMissing(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "ti4")
	s, err := e.g.open(ctx, wt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(indexPath(t, wt)); err != nil {
		t.Fatal(err)
	}
	p, cleanup, err := s.tempIndex(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if _, err := os.Stat(p); err == nil {
		t.Errorf("a missing index produced a file at %s", p)
	}
}

func TestSnapshotTreatsAMissingIndexAsEmpty(t *testing.T) {
	e := newEnv(t)
	wt := e.agent(t, "ti2")
	write(t, filepath.Join(wt, "new.txt"), "n\n")
	if err := os.Remove(indexPath(t, wt)); err != nil {
		t.Fatal(err)
	}
	res, err := e.g.Snapshot(ctx, wt, "p")
	if err != nil || res.Commit == "" {
		t.Fatalf("snapshot with a missing index: %+v %v", res, err)
	}
}
