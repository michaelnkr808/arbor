package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// linkedFolder makes <home>/<name> a symlink to a folder outside the home.
func linkedFolder(t *testing.T, w *Workspace, name string) string {
	t.Helper()
	outside := t.TempDir()
	if err := os.MkdirAll(w.home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(w.home, name)); err != nil {
		t.Fatal(err)
	}
	return outside
}

func assertEmpty(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("something was written outside the home: %v", entries)
	}
}

func TestCreateRoleRefusesLinkedRolesFolder(t *testing.T) {
	w := newWS(t)
	outside := linkedFolder(t, w, "roles")
	err := w.CreateRole("new.md", "New", RoleAgent)
	if err == nil || !strings.Contains(err.Error(), "outside Arbor's home") {
		t.Fatalf("want an outside-home refusal, got %v", err)
	}
	assertEmpty(t, outside)
}

func TestCreateRoleStillWorksInsideHome(t *testing.T) {
	w := newWS(t)
	if err := w.CreateRole("a.md", "A", RoleAgent); err != nil {
		t.Fatal(err)
	}
	if err := w.CreateRole("a.md", "A", RoleAgent); !errors.Is(err, ErrRoleExists) {
		t.Fatalf("want ErrRoleExists, got %v", err)
	}
}

func TestWriteRoleExamplesRefusesLinkedRolesFolder(t *testing.T) {
	w := newWS(t)
	outside := linkedFolder(t, w, "roles")
	_, err := w.WriteRoleExamples("")
	if err == nil || !strings.Contains(err.Error(), "outside Arbor's home") {
		t.Fatalf("want an outside-home refusal, got %v", err)
	}
	assertEmpty(t, outside)
}
