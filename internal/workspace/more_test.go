package workspace

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestPermissionAllowRejected(t *testing.T) {
	if err := checkPermission("allow"); err == nil {
		t.Error("allow is not a Claude Code permission mode")
	}
	for _, mode := range []string{"acceptEdits", "plan", "manual", "dontAsk", "auto"} {
		if err := checkPermission(mode); err != nil {
			t.Errorf("%s rejected: %v", mode, err)
		}
	}
}

func TestCorruptFilesNamedAndNotOverwritten(t *testing.T) {
	w := newWS(t)
	if err := os.MkdirAll(w.home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.projectsPath(), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ListProjects(); err == nil || !strings.Contains(err.Error(), "projects.json") {
		t.Errorf("error = %v, want it to name projects.json", err)
	}
	if _, err := w.AddProject(mkdir(t, "r")); err == nil {
		t.Error("AddProject should fail on a damaged list")
	}
	if got, _ := os.ReadFile(w.projectsPath()); string(got) != "{broken" {
		t.Errorf("corrupt file was overwritten: %q", got)
	}
}

func TestProjectForEmptyAndRelative(t *testing.T) {
	w := newWS(t)
	w.AddProject(mkdir(t, "repo"))
	for _, dir := range []string{"", ".", "repo", "../x"} {
		if _, ok, err := w.ProjectFor(dir); ok || err != nil {
			t.Errorf("ProjectFor(%q) = %v, %v; want not found", dir, ok, err)
		}
	}
	if isInside("/a/b", "") || isInside("", "") || isInside("", "/a") {
		t.Error("isInside must not match with an empty path")
	}
}

func TestProjectForIgnoresCapitalsOnMac(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("capitals only matter on macOS")
	}
	w := newWS(t)
	dir := mkdir(t, "MyRepo")
	p, _ := w.AddProject(dir)
	gone := filepath.Join(strings.ToUpper(filepath.Dir(dir)), "myrepo", "deleted")
	if got, ok, _ := w.ProjectFor(gone); !ok || got.ID != p.ID {
		t.Errorf("got %+v %v, want the project", got, ok)
	}
}

func TestAddProjectNotAFolder(t *testing.T) {
	w := newWS(t)
	file := filepath.Join(mkdir(t), "file.txt")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.AddProject(file); err == nil {
		t.Error("a file is not a project folder")
	}
}

func TestIDCollisionLengthensHash(t *testing.T) {
	path := "/some/place/app"
	taken := []Project{{ID: projectIDWithHash(path, 6), Path: "/elsewhere"}}
	id := uniqueID(taken, path)
	if id == taken[0].ID || !strings.HasPrefix(id, "app-") {
		t.Errorf("id = %q", id)
	}
}

func TestLogCapKeepsValidUTF8(t *testing.T) {
	w := newWS(t)
	// One ASCII letter first shifts every later rune off a 2-byte boundary.
	if err := w.Append("Arbor", "a"+strings.Repeat("é", 1000)); err != nil {
		t.Fatal(err)
	}
	text := readLog(t, w, "2026-11-08")
	if !utf8.ValidString(text) {
		t.Fatal("log line is not valid UTF-8")
	}
	body := strings.TrimPrefix(strings.TrimSuffix(text, "\n"), "- 10:42 · Arbor · ")
	if got := len([]rune(body)); got != maxLogText+1 { // 300 characters plus the ellipsis
		t.Errorf("body has %d characters, want %d", got, maxLogText+1)
	}
}

func TestTwoHandlesAppendWithoutLosingLines(t *testing.T) {
	a := newWS(t)
	b := Open(a.home) // like a second Arbor window
	b.SetClock(a.now)
	var wg sync.WaitGroup
	for _, w := range []*Workspace{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if err := w.Append("Arbor", "event"); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	text := readLog(t, a, "2026-11-08")
	if n := strings.Count(text, "\n"); n != 100 {
		t.Errorf("got %d lines, want 100", n)
	}
}

func TestConcurrentUse(t *testing.T) {
	w := newWS(t)
	p, err := w.AddProject(mkdir(t, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := w.ListProjects(); err != nil {
				t.Error(err)
			}
			if err := w.Append(p.Name, "event"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
