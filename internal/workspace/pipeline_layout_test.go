package workspace

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPipelineOrderIsKeptPerProjectInItsFolder(t *testing.T) {
	w := Open(t.TempDir())
	got, err := w.UpdatePipelineOrder("p1", func(old []string) []string {
		if len(old) != 0 {
			t.Errorf("a new file starts with %v", old)
		}
		return []string{"agent:k2", "agent:k1", "agent:k2"}
	})
	if err != nil || !slices.Equal(got, []string{"agent:k2", "agent:k1"}) {
		t.Fatalf("saved %v %v", got, err)
	}
	if want := filepath.Join(w.Home(), "projects", "p1", PipelineLayoutFile); w.PipelineLayoutPath("p1") != want {
		t.Errorf("path %s, want %s", w.PipelineLayoutPath("p1"), want)
	}
	if info, err := os.Stat(w.PipelineLayoutPath("p1")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("layout file %v %v", info, err)
	}
	if back, err := w.ReadPipelineOrder("p1"); err != nil || !slices.Equal(back, got) {
		t.Errorf("read back %v %v", back, err)
	}
	if other, err := w.ReadPipelineOrder("p2"); err != nil || len(other) != 0 {
		t.Errorf("another project has %v %v", other, err)
	}
	if _, err := w.UpdatePipelineOrder("p1", func(old []string) []string {
		if !slices.Equal(old, got) {
			t.Errorf("the change sees %v, not what is on disk", old)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if back, _ := w.ReadPipelineOrder("p1"); len(back) != 0 {
		t.Errorf("after a reset %v", back)
	}
}

func TestPipelineOrderRefusesABadProjectAndReadsADamagedFileAsNone(t *testing.T) {
	w := Open(t.TempDir())
	for _, id := range []string{"", "..", "a/b", "\x00elsewhere"} {
		if _, err := w.UpdatePipelineOrder(id, func([]string) []string { return []string{"you"} }); err == nil {
			t.Errorf("project %q was saved", id)
		}
	}
	path := w.PipelineLayoutPath("p1")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := w.ReadPipelineOrder("p1"); err == nil || len(got) != 0 {
		t.Errorf("a damaged file read as %v %v", got, err)
	}
}
