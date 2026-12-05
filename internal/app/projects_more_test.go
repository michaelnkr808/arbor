package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// With -session nothing switches either (no project is "open"), so the
// Projects page opens; only removing the project whose file -session names is
// refused, since its records would have nowhere to go.
func TestSessionOverrideStillOpensTheProjectsPage(t *testing.T) {
	env := newProjectEnv(t)
	env.m.SetSessionOverride()
	command(env.m, "project")
	if !env.m.switcherOpen() {
		t.Fatalf("the Projects page did not open with -session: %q", env.m.statusMessage())
	}
	openSwitcherOn(t, env.m, env.a.ID)
	press(env.m, "d")
	if env.m.switcher.mode != ui.SwitchList || !strings.Contains(env.m.switcher.message, "-session") {
		t.Errorf("removing the -session project: mode %v message %q", env.m.switcher.mode, env.m.switcher.message)
	}
}

// Another window holding B's lock (in the middle of a change, or an older
// Arbor that keeps it) does not stop B from becoming this window's own
// project (rehomeTo), and what would change it says why it did nothing.
func TestRehomeGoesAheadWhileAnotherWindowHoldsTheProject(t *testing.T) {
	env := newProjectEnv(t)
	other := workspace.Open(env.ws.Home()) // another Arbor window
	held, err := other.LockProject(env.b.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()

	ownProjectIs(t, env.m, env.b)

	if env.m.ProjectID() != env.b.ID {
		t.Fatal("the rehome was refused")
	}
	press(env.m, "d")
	if !strings.Contains(env.m.notice, "window is changing "+env.b.Name) || !strings.Contains(env.m.notice, "d did nothing") {
		t.Errorf("notice = %q", env.m.notice)
	}
	// Once the other window lets go, B's keys act again.
	held.Release()
	press(env.m, "d")
	if strings.Contains(env.m.notice, "did nothing") {
		t.Errorf("after the other window let go: notice = %q", env.m.notice)
	}
}

// Between messages a window holds no project's lock, before or after a switch.
func TestNoLockIsHeldBetweenMessages(t *testing.T) {
	env := newProjectEnv(t)
	other := workspace.Open(env.ws.Home())
	switchViaUI(t, env.m, env.b.ID)
	for _, p := range []workspace.Project{env.a, env.b} {
		free, err := other.LockProject(p.ID, 0)
		if err != nil {
			t.Fatalf("%s is still locked: %v", p.Name, err)
		}
		free.Release()
	}
}

func TestBrokenSessionFileKeepsYouInPlaceAndIsNotTouched(t *testing.T) {
	env := newProjectEnv(t)
	broken := env.ws.SessionPath(env.b.ID)
	if err := os.MkdirAll(filepath.Dir(broken), 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte("{this is not json")
	if err := os.WriteFile(broken, original, 0o600); err != nil {
		t.Fatal(err)
	}

	switchViaUI(t, env.m, env.b.ID)
	env.m.View()

	if env.m.ProjectID() != env.a.ID {
		t.Fatal("going to a project changed the window's own project")
	}
	after, err := os.ReadFile(broken)
	if err != nil || string(after) != string(original) {
		t.Errorf("the broken file changed: %q (%v)", after, err)
	}
	if err := env.m.rehomeTo(env.b); err == nil || !strings.Contains(err.Error(), "left untouched") && !strings.Contains(err.Error(), "records") {
		t.Errorf("rehoming to the broken project: %v", err)
	}
	// Quitting must not write over it either (the open tree is A's).
	env.m.Shutdown()
	after, _ = os.ReadFile(broken)
	if string(after) != string(original) {
		t.Error("quitting overwrote B's broken file")
	}
	// No lock is left held after the failed attempt.
	free, err := workspace.Open(env.ws.Home()).LockProject(env.b.ID, 0)
	if err != nil {
		t.Fatalf("a failed switch left B locked: %v", err)
	}
	free.Release()
}

func TestOpenTreeErrorNamesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	if err := os.WriteFile(path, []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenTree(path)
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "left untouched") {
		t.Errorf("error = %v", err)
	}
}

func TestAddFolderRefusesHomeRootAndGitFolders(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	gitDir := filepath.Join(env.userHome, "repo", ".git", "hooks")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"~", env.userHome, "/", gitDir} {
		command(m, "project")
		press(m, "a")
		typeInto(m, bad)
		press(m, "enter")
		if m.switcher.message == "" || strings.Contains(m.switcher.message, "not an existing") {
			t.Errorf("%q: want a plain refusal, got %q", bad, m.switcher.message)
		}
		press(m, "esc")
		press(m, "esc")
	}
	if projects, _ := env.ws.ListProjects(); len(projects) != 3 {
		t.Errorf("nothing should have been added: %+v", projects)
	}
}

func TestFolderRefusalComparesFoldersNotSpellings(t *testing.T) {
	home := realDir(t)
	link := filepath.Join(realDir(t), "home-link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	if !IsHomeOrRoot(link, home) {
		t.Error("a link to the home folder is the home folder")
	}
	if !IsHomeOrRoot("/", home) {
		t.Error("/ is Personal territory")
	}
	if IsHomeOrRoot(realDir(t), home) {
		t.Error("an ordinary folder is not home")
	}
}
