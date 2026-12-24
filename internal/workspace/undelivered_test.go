package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUndeliveredCleansOnlyItsOwnOldFiles(t *testing.T) {
	w := Open(t.TempDir())
	dir := filepath.Join(w.Home(), UndeliveredDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-8 * 24 * time.Hour)
	put := func(path string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		return path
	}
	mine := put(filepath.Join(dir, "0123456789abcdef.txt"))
	notes := put(filepath.Join(dir, "my-notes.md"))
	near := put(filepath.Join(dir, "0123456789abcdef.txt.bak"))
	if _, err := w.KeepUndelivered(NewHeldID(), "a", "b", "text", now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Errorf("Arbor's own old file stays: %v", err)
	}
	for _, p := range []string{notes, near} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestUndeliveredRefusesALinkedFolder(t *testing.T) {
	w := Open(t.TempDir())
	other := filepath.Join(w.Home(), "other")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(other, "0123456789abcdef.txt")
	if err := os.WriteFile(kept, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(kept, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(w.Home(), UndeliveredDir)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.KeepUndelivered(NewHeldID(), "a", "b", "text", time.Now()); err == nil {
		t.Error("written through a link")
	}
	if left, _ := os.ReadDir(other); len(left) != 1 {
		t.Errorf("the linked folder holds %v", left)
	}
}
