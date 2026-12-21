package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MCPPrintFor is the fingerprint of what a start would hand now: the name of
// the file MCPConfigFileFor writes, without writing it, or "none".
func TestMCPPrintForNamesTheFileAStartWouldGet(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	p1 := w.MCPPrintFor("p1")
	if _, err := os.Stat(w.MCPDir()); !os.IsNotExist(err) {
		t.Fatalf("MCPPrintFor wrote files: %v", err)
	}
	file, _, err := w.MCPConfigFileFor("p1")
	if err != nil || file == "" {
		t.Fatal(file, err)
	}
	if want := strings.TrimSuffix(filepath.Base(file), ".json"); p1 != want || len(p1) != 16 {
		t.Fatalf("print %q, file %q", p1, file)
	}
	if p3 := w.MCPPrintFor("p3"); p3 == p1 || p3 == "none" {
		t.Fatalf("p3 gets only gh: %q", p3)
	}
	if p2 := w.MCPPrintFor("p2"); p2 != "none" {
		t.Fatalf("p2 gets nothing: %q", p2)
	}
	if got := mcpHome(t, "", 0).MCPPrintFor("p1"); got != "none" {
		t.Fatalf("no list: %q", got)
	}
}

// A list that can't be read or was refused is unknown, not "none": nobody
// can be said to run with an old list then.
func TestMCPPrintForIsUnknownForARefusedList(t *testing.T) {
	w := mcpHome(t, "{broken", 0o600)
	if got := w.MCPPrintFor("p1"); got != "" {
		t.Fatalf("a damaged list: %q", got)
	}
	w = mcpHome(t, twoServers, 0o600)
	_ = os.Chmod(w.MCPPath(), 0o000)
	t.Cleanup(func() { _ = os.Chmod(w.MCPPath(), 0o600) })
	if os.Getuid() != 0 {
		if got := w.MCPPrintFor("p1"); got != "" {
			t.Fatalf("an unreadable list: %q", got)
		}
	}
}

// ProjectsForDirs is ProjectFor for several folders at once.
func TestProjectsForDirsIsProjectForEach(t *testing.T) {
	w := Open(t.TempDir())
	outer, inner := t.TempDir(), ""
	inner = filepath.Join(outer, "sub")
	if err := os.MkdirAll(filepath.Join(inner, "deep"), 0o755); err != nil {
		t.Fatal(err)
	}
	po, err := w.AddProject(outer)
	if err != nil {
		t.Fatal(err)
	}
	pi, err := w.AddProject(inner)
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := t.TempDir()
	got, err := w.ProjectsForDirs([]string{outer, filepath.Join(inner, "deep"), elsewhere, "relative"})
	if err != nil {
		t.Fatal(err)
	}
	if got[outer].ID != po.ID || got[filepath.Join(inner, "deep")].ID != pi.ID || len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	for _, dir := range []string{outer, filepath.Join(inner, "deep"), elsewhere} {
		want, ok, _ := w.ProjectFor(dir)
		if got[dir].ID != want.ID || (got[dir].ID != "") != ok {
			t.Errorf("%s: %v, ProjectFor says %v %v", dir, got[dir], want, ok)
		}
	}
}

func TestMCPPrintForIsNoneUnderAManagedList(t *testing.T) {
	w := mcpHome(t, twoServers, 0o600)
	_ = os.WriteFile(ManagedMCPPaths[0], []byte("{}"), 0o644)
	if got := w.MCPPrintFor("p1"); got != "none" {
		t.Fatalf("a managed list passes nothing: %q", got)
	}
}
