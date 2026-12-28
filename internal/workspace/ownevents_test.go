package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func reportingKind(t *testing.T) programs.Kind {
	t.Helper()
	for _, k := range programs.All() {
		if k.Reporter().Set() {
			return k
		}
	}
	t.Fatal("no program has a reporter")
	return programs.Kind{}
}

func TestOpeningOwnEventsDropsAnEarlierRunsFile(t *testing.T) {
	w := Open(t.TempDir())
	path, err := w.OpenOwnEvents("a/b ..")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != filepath.Join(w.Home(), OwnEventsDir) || path != w.OwnEventsPath("a/b ..") || path == w.OwnEventsPath("a") {
		t.Errorf("path %s", path)
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("folder %v %v", info, err)
	}
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.OpenOwnEvents("a/b .."); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("the earlier run's file is still there: %v", err)
	}
	if _, err := w.OpenOwnEvents(""); err == nil {
		t.Error("an agent with no name got a file")
	}
}

func TestAReporterIsPlacedOnceAndPutRight(t *testing.T) {
	w, k := Open(t.TempDir()), reportingKind(t)
	dir, err := w.PlaceReporter(k)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, k.Reporter().File)
	before, err := os.Stat(path)
	if err != nil || before.Mode().Perm() != 0o600 || !strings.HasPrefix(dir, w.Home()) {
		t.Fatalf("%s %v %v", dir, before, err)
	}
	if again, err := w.PlaceReporter(k); err != nil || again != dir {
		t.Errorf("again %s %v", again, err)
	}
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("the same file was written again: %v", err)
	}
	if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.PlaceReporter(k); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != k.Reporter().Text {
		t.Errorf("a changed file was left as it was: %v", err)
	}
	if _, err := w.PlaceReporter(programs.Kind{Name: "Nothing"}); err == nil {
		t.Error("a program with no reporter got one")
	}
}

func TestOwnEventsStayInsideArborsHome(t *testing.T) {
	outside := t.TempDir()
	for _, folder := range []string{OwnEventsDir, reportersDir} {
		w := Open(t.TempDir())
		if err := os.Symlink(outside, filepath.Join(w.Home(), folder)); err != nil {
			t.Fatal(err)
		}
		if folder == OwnEventsDir {
			if _, err := w.OpenOwnEvents("a"); err == nil {
				t.Error("events go through a link out of the home")
			}
			continue
		}
		if _, err := w.PlaceReporter(reportingKind(t)); err == nil {
			t.Error("the reporter goes through a link out of the home")
		}
	}
	if left, err := os.ReadDir(outside); err != nil || len(left) != 0 {
		t.Errorf("written outside the home: %v %v", left, err)
	}
}

func TestPruningOwnEventsKeepsAgentsAndNewFiles(t *testing.T) {
	w, now := Open(t.TempDir()), time.Now()
	for name, age := range map[string]time.Duration{"kept": time.Hour, "old": time.Hour, "new": 0} {
		path, err := w.OpenOwnEvents(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.PruneOwnEvents([]string{"kept"}, now.Add(-time.Minute)); n != 1 {
		t.Errorf("removed %d", n)
	}
	for name, want := range map[string]bool{"kept": true, "old": false, "new": true} {
		if _, err := os.Lstat(w.OwnEventsPath(name)); (err == nil) != want {
			t.Errorf("%s: there %v, want %v", name, err == nil, want)
		}
	}
}
