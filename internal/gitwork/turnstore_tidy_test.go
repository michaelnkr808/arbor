package gitwork

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ageObjects(t *testing.T, dir string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	err := filepath.WalkDir(filepath.Join(dir, "objects"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return os.Chtimes(p, old, old)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTidyKeepsTheStartOfATurnUnderWay(t *testing.T) {
	e := newTurnEnv(t)
	write(t, filepath.Join(e.repo, "deep", "er", "one.txt"), "not committed 1\n")
	write(t, filepath.Join(e.repo, "f.txt"), "before the turn\n")
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "dropped\n")
	dropped := e.capture(t, base)
	for round := range 3 {
		ageObjects(t, e.ts.dir)
		if err := e.ts.Tidy(ctx, []string{base}); err != nil {
			t.Fatal(err)
		}
		if ok, _ := e.ts.HasRecord(dropped.Record); ok {
			t.Fatalf("round %d: a record no ref reaches is still there", round)
		}
	}
	write(t, filepath.Join(e.repo, "f.txt"), "after the turn\n")
	write(t, filepath.Join(e.repo, "deep", "er", "one.txt"), "not committed 2\n")
	c := e.capture(t, base)
	d, err := e.ts.DiffTurn(ctx, c.Record, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-before the turn", "+after the turn", "-not committed 1", "+not committed 2"} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("the turn's diff lacks %q:\n%s", want, d.Text)
		}
	}
}

func TestTidyKeepsABaseThatWasInAPack(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	write(t, filepath.Join(e.repo, "f.txt"), "v1\n")
	c := e.capture(t, base)
	ref := TurnRefName(e.repo, 1)
	if err := e.ts.UpdateTurnRef(ctx, ref, c.Record); err != nil {
		t.Fatal(err)
	}
	if err := e.ts.Tidy(ctx, []string{c.Base}); err != nil {
		t.Fatal(err)
	}
	if err := e.ts.DeleteTurnRefs([]string{ref}); err != nil {
		t.Fatal(err)
	}
	ageObjects(t, e.ts.dir)
	if err := e.ts.Tidy(ctx, []string{c.Base}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := e.ts.HasRecord(c.Record); ok {
		t.Error("the dropped record is still there")
	}
	write(t, filepath.Join(e.repo, "f.txt"), "v2\n")
	d, err := e.ts.DiffTurn(ctx, e.capture(t, c.Base).Record, 0)
	if err != nil || !strings.Contains(d.Text, "-v1") || !strings.Contains(d.Text, "+v2") {
		t.Fatalf("the diff after the tidy: %v %+v", err, d)
	}
}

func TestTidyRemovesThePacksAKilledRepackLeft(t *testing.T) {
	e := newTurnEnv(t)
	base := e.baseline(t)
	packs := filepath.Join(e.ts.dir, "objects", "pack")
	if err := os.MkdirAll(packs, 0o700); err != nil {
		t.Fatal(err)
	}
	left, fresh := filepath.Join(packs, ".tmp-1-pack-old.pack"), filepath.Join(packs, ".tmp-2-pack-new.pack")
	write(t, left, "half")
	write(t, fresh, "half")
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(left, old, old); err != nil {
		t.Fatal(err)
	}
	if err := e.ts.Tidy(ctx, []string{base}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(left); !os.IsNotExist(err) {
		t.Errorf("the old half-written pack is still there: %v", err)
	}
	if _, err := os.Lstat(fresh); err != nil {
		t.Errorf("a pack written just now went: %v", err)
	}
}
