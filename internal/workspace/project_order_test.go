package workspace

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestProjectOrderIsKeptInArborsHome(t *testing.T) {
	w := Open(t.TempDir())
	if got, err := w.ReadProjectOrder(); err != nil || len(got) != 0 {
		t.Fatalf("with no file: %v %v", got, err)
	}
	got, err := w.UpdateProjectOrder(func([]string) []string { return []string{"p2", "p1", "p2"} })
	if err != nil || !slices.Equal(got, []string{"p2", "p1"}) {
		t.Fatalf("saved %v %v", got, err)
	}
	if want := filepath.Join(w.Home(), ProjectOrderFile); w.ProjectOrderPath() != want {
		t.Errorf("path %s, want %s", w.ProjectOrderPath(), want)
	}
	if info, err := os.Stat(w.ProjectOrderPath()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("project order file %v %v", info, err)
	}
	if _, err := Open(w.Home()).UpdateProjectOrder(func(old []string) []string {
		if !slices.Equal(old, got) {
			t.Errorf("the other window's change sees %v", old)
		}
		return append(old, "p3")
	}); err != nil {
		t.Fatal(err)
	}
	if back, err := w.ReadProjectOrder(); err != nil || !slices.Equal(back, []string{"p2", "p1", "p3"}) {
		t.Errorf("read back %v %v", back, err)
	}
}

func TestADamagedOrTooBigProjectOrderReadsAsNoneAndIsWrittenWhole(t *testing.T) {
	for what, data := range map[string][]byte{
		"damaged": []byte("{not json"),
		"too big": append([]byte(`{"order":["p1"]}`), bytes.Repeat([]byte(" "), maxLayoutBytes)...),
	} {
		w := Open(t.TempDir())
		if err := os.WriteFile(w.ProjectOrderPath(), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := w.ReadProjectOrder(); err == nil || len(got) != 0 {
			t.Errorf("%s: read %v %v", what, got, err)
		}
		if _, err := w.UpdateProjectOrder(func(old []string) []string {
			if len(old) != 0 {
				t.Errorf("%s: the change sees %v", what, old)
			}
			return []string{"p2"}
		}); err != nil {
			t.Fatal(err)
		}
		if back, err := w.ReadProjectOrder(); err != nil || !slices.Equal(back, []string{"p2"}) {
			t.Errorf("%s: after a save %v %v", what, back, err)
		}
	}
}

func TestAnOrderThatDidNotChangeIsNotWritten(t *testing.T) {
	w := Open(t.TempDir())
	same := func(old []string) []string { return old }
	if _, err := w.UpdateProjectOrder(same); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.ProjectOrderPath()); !os.IsNotExist(err) {
		t.Errorf("a file was written for no order: %v", err)
	}
	wrote := "{\"order\":[\"p2\",\"p1\"]}"
	if err := os.WriteFile(w.ProjectOrderPath(), []byte(wrote), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := w.UpdateProjectOrder(same); err != nil || !slices.Equal(got, []string{"p2", "p1"}) {
		t.Errorf("got %v, %v", got, err)
	}
	if left, err := os.ReadFile(w.ProjectOrderPath()); err != nil || string(left) != wrote {
		t.Errorf("the file was written again: %q, %v", left, err)
	}
}
