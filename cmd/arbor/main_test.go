package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/app"
	"github.com/michaelnkr808/arbor/internal/procgroup"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// folder makes a real, empty folder and returns its resolved path.
func folder(t *testing.T) string {
	t.Helper()
	path, err := workspace.CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// start is startOnHome and then Esc: the list, where most tests press keys.
func start(t *testing.T, opts startOptions) *app.Model {
	t.Helper()
	model := startOnHome(t, opts)
	model.View()                               // a key only counts once its screen was drawn
	model.Update(tea.KeyMsg{Type: tea.KeyEsc}) // Arbor starts on Home; Esc goes to the list
	return model
}

// startOnHome builds a model the way main does, with a fresh Arbor home, and
// gives it a wide window so the whole status line is visible. Arbor starts on
// Home, so that is what shows.
func startOnHome(t *testing.T, opts startOptions) *app.Model {
	t.Helper()
	if opts.configDir == "" {
		opts.configDir = t.TempDir()
	}
	if opts.userHome == "" {
		opts.userHome = folder(t)
	}
	model, err := buildModel(opts)
	if err != nil {
		t.Fatal(err)
	}
	model.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	return model
}

// savedRoot is the root title in a session file.
func savedRoot(t *testing.T, path string) string {
	t.Helper()
	state, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return state.Nodes[state.RootID].Title
}

func TestStartInFolderOpensItsProject(t *testing.T) {
	root, home := folder(t), t.TempDir()
	model := start(t, startOptions{configDir: home, root: root})
	ws := workspace.Open(home)
	project, found, err := ws.FindProject(root)
	if err != nil || !found {
		t.Fatalf("the starting folder was not added as a project: %v", err)
	}
	if model.ProjectID() != project.ID {
		t.Errorf("open project = %q, want %q", model.ProjectID(), project.ID)
	}
	if view := model.View(); !strings.Contains(view, filepath.Base(root)) {
		t.Errorf("project name missing from the screen:\n%s", view)
	}
}

func TestStartInUserHomeOpensPersonal(t *testing.T) {
	userHome := folder(t)
	model := start(t, startOptions{root: userHome, userHome: userHome})
	if model.ProjectID() != workspace.PersonalID {
		t.Errorf("open project = %q, want Personal", model.ProjectID())
	}
	view := model.View()
	if strings.Contains(view, "can't be a project") {
		t.Errorf("starting in the home folder is normal, not a problem:\n%s", view)
	}
}

func TestStartInUserHomeThroughASymlinkOpensPersonal(t *testing.T) {
	userHome := folder(t)
	link := filepath.Join(folder(t), "home-link")
	if err := os.Symlink(userHome, link); err != nil {
		t.Fatal(err)
	}
	model := start(t, startOptions{root: link, userHome: userHome})
	if model.ProjectID() != workspace.PersonalID {
		t.Errorf("open project = %q, want Personal", model.ProjectID())
	}
}

func TestStartWithUnknownFolderOpensPersonal(t *testing.T) {
	model := start(t, startOptions{root: ""})
	if model.ProjectID() != workspace.PersonalID {
		t.Errorf("open project = %q, want Personal", model.ProjectID())
	}
}

func TestStartInsideGitFolderOpensPersonalWithANote(t *testing.T) {
	root := filepath.Join(folder(t), ".git", "hooks")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	model := startOnHome(t, startOptions{configDir: home, root: root})
	if model.ProjectID() != workspace.PersonalID {
		t.Errorf("open project = %q, want Personal", model.ProjectID())
	}
	if view := model.View(); !strings.Contains(view, ".git folder") {
		t.Errorf("status line does not give the reason:\n%s", view)
	}
	if projects, _ := workspace.Open(home).ListProjects(); len(projects) != 1 {
		t.Errorf("no project should have been added: %+v", projects)
	}
}

func TestStartInRootFolderOpensPersonal(t *testing.T) {
	model := start(t, startOptions{root: "/"})
	if model.ProjectID() != workspace.PersonalID {
		t.Errorf("open project = %q, want Personal", model.ProjectID())
	}
}

// Two Arbor windows may have the same project open: the start takes no lock,
// and none is left held once both are running.
func TestTwoWindowsOpenTheSameProject(t *testing.T) {
	root, home := folder(t), t.TempDir()
	first := start(t, startOptions{configDir: home, root: root})
	second, err := buildModel(startOptions{configDir: home, root: root, userHome: folder(t)})
	if err != nil {
		t.Fatalf("the second window was refused: %v", err)
	}
	if first.ProjectID() != second.ProjectID() {
		t.Fatalf("projects %q and %q, want the same", first.ProjectID(), second.ProjectID())
	}
	lock, err := workspace.Open(home).LockProject(first.ProjectID(), 0)
	if err != nil {
		t.Fatalf("a start left the project's lock held: %v", err)
	}
	lock.Release()
}

func TestBrokenSessionRefusesToStartAndNamesTheFile(t *testing.T) {
	root, home := folder(t), t.TempDir()
	ws := workspace.Open(home)
	project, err := ws.AddProject(root)
	if err != nil {
		t.Fatal(err)
	}
	path := ws.SessionPath(project.ID)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = buildModel(startOptions{configDir: home, root: root, userHome: folder(t)})
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("error should name %s: %v", path, err)
	}
	if data, _ := os.ReadFile(path); string(data) != "{broken" {
		t.Error("the broken file must be left untouched")
	}
	// The failed start must not keep the project locked.
	lock, err := ws.LockProject(project.ID, 0)
	if err != nil {
		t.Fatalf("lock left behind: %v", err)
	}
	lock.Release()
}

// With claude missing, Arbor starts with nothing covering the list: the
// startup notes show first, then one plain line says Claude Code is not ready.
func TestClaudeMissingAtStartOpensNothingAndSaysSoInOneLine(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	userHome := folder(t)
	configDir := t.TempDir()
	model, err := buildModel(startOptions{configDir: configDir, root: userHome, userHome: userHome, startNote: "A startup note"})
	if err != nil {
		t.Fatal(err)
	}
	model.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	view := model.View()
	if !strings.Contains(view, "A startup note") || strings.Contains(view, "API keys") {
		t.Fatalf("the start should show the note and no key screen:\n%s", view)
	}
	model.Update(tea.KeyMsg{Type: tea.KeyEsc}) // Home to the list: the note is still there
	if view = model.View(); !strings.Contains(view, "A startup note") {
		t.Fatalf("the note should stay until the list is reached:\n%s", view)
	}
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	view = model.View()
	if strings.Contains(view, "A startup note") {
		t.Error("the note should go away once the user has pressed a key")
	}
	if n := strings.Count(view, "Claude Code is not ready (claude not found on PATH)"); n != 1 {
		t.Errorf("the not-ready line shows %d times:\n%s", n, view)
	}
}

// With -session nothing switches either (no project is "open"), so the
// Projects page opens as it does without it.
func TestSessionFlagStillOpensTheProjectsPage(t *testing.T) {
	explicit := filepath.Join(t.TempDir(), "mine.json")
	model := start(t, startOptions{root: folder(t), sessionPath: explicit})
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":")})
	for _, r := range "project" {
		model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	view := model.View()
	if strings.Contains(view, "Started with -session") || !strings.Contains(view, "go to") {
		t.Errorf("the Projects page should open:\n%s", view)
	}
}

func TestSessionLoadsFromTheWorkspacePathAndSavesThere(t *testing.T) {
	root, home := folder(t), t.TempDir()
	ws := workspace.Open(home)
	project, err := ws.AddProject(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := tree.Save(ws.SessionPath(project.ID), tree.NewManager("Saved goal").State()); err != nil {
		t.Fatal(err)
	}
	model := start(t, startOptions{configDir: home, root: root})
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if err := model.SaveErr(); err != nil {
		t.Fatal(err)
	}
	if got := savedRoot(t, ws.SessionPath(project.ID)); got != "Saved goal" {
		t.Errorf("saved root = %q", got)
	}
}

func TestFreshProjectStartsWithRootNode(t *testing.T) {
	home, root := t.TempDir(), folder(t)
	model := start(t, startOptions{configDir: home, root: root})
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	ws := workspace.Open(home)
	project, _, _ := ws.FindProject(root)
	if got := savedRoot(t, ws.SessionPath(project.ID)); got != "Root" {
		t.Errorf("a new project should start with a tree titled Root, saved root = %q", got)
	}
}

func TestSessionFlagOverridesTheProjectFile(t *testing.T) {
	root, home := folder(t), t.TempDir()
	explicit := filepath.Join(t.TempDir(), "mine.json")
	if err := tree.Save(explicit, tree.NewManager("From the flag").State()); err != nil {
		t.Fatal(err)
	}
	model := start(t, startOptions{configDir: home, root: root, sessionPath: explicit})
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	ws := workspace.Open(home)
	project, _, _ := ws.FindProject(root)
	if _, err := os.Stat(ws.SessionPath(project.ID)); !os.IsNotExist(err) {
		t.Errorf("the project's own session file should not be written (stat: %v)", err)
	}
	if got := savedRoot(t, explicit); got != "From the flag" {
		t.Errorf("explicit file root = %q", got)
	}
}

func TestOldArborSessionIsImportedAndOriginalKept(t *testing.T) {
	root, home := folder(t), t.TempDir()
	old := filepath.Join(root, ".arbor", "session.json")
	if err := tree.Save(old, tree.NewManager("Old session").State()); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(old)
	model := start(t, startOptions{configDir: home, root: root})
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	ws := workspace.Open(home)
	project, _, _ := ws.FindProject(root)
	if got := savedRoot(t, ws.SessionPath(project.ID)); got != "Old session" {
		t.Errorf("old session was not imported: saved root = %q", got)
	}
	after, err := os.ReadFile(old)
	if err != nil || string(before) != string(after) {
		t.Errorf("the original .arbor/session.json must be left alone (err %v)", err)
	}
}

func TestFailedImportStillStartsAndShowsTheReason(t *testing.T) {
	root := folder(t)
	// A .arbor that is a link is refused by the import.
	if err := os.Symlink(folder(t), filepath.Join(root, ".arbor")); err != nil {
		t.Fatal(err)
	}
	model := startOnHome(t, startOptions{root: root})
	if model.ProjectID() == workspace.PersonalID || model.ProjectID() == "" {
		t.Fatalf("the folder's project should still open, got %q", model.ProjectID())
	}
	if view := model.View(); !strings.Contains(view, "could not be imported") {
		t.Errorf("status line does not show the import problem:\n%s", view)
	}
}

func TestStartNeverWritesIntoTheRepo(t *testing.T) {
	root := folder(t)
	model := start(t, startOptions{root: root})
	model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("Arbor wrote into the repo: %v", entries)
	}
}

// Plain "arbor" opens on Home with the menu cursor on Agents, whether or not
// the settings file exists or says anything about a tour; Enter goes to the list.
func TestStartOpensOnHomeThenEnterShowsTheList(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"tour_seen": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(procgroup.ReopenForTest)
	model := startOnHome(t, startOptions{configDir: home, root: folder(t)})
	if view := model.View(); !strings.Contains(view, "all sessions by project") || !strings.Contains(view, "> agents") {
		t.Fatalf("Arbor should start on Home with the cursor on Agents:\n%s", view)
	}
	// A key typed the instant a page is drawn is not an answer to it: press
	// Enter until it counts.
	var view string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		model.View()
		model.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if view = model.View(); !strings.Contains(view, "all sessions by project") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(view, "Nothing open yet.") {
		t.Errorf("Enter on Agents should show the list:\n%s", view)
	}
	model.Shutdown()
}

// TestStartLandsOnTheOneScreen checks the real startup path: Arbor opens on the
// one screen (the list of projects and agents, and the welcome), with no numbered
// views and no tab line.
func TestStartLandsOnTheOneScreen(t *testing.T) {
	model := start(t, startOptions{root: folder(t)})
	view := model.View()
	for _, want := range []string{"arbor · 1 project", "Nothing open yet.", "c   start a new agent"} {
		if !strings.Contains(view, want) {
			t.Errorf("%q missing: Arbor should start on the one screen:\n%s", want, view)
		}
	}
	for _, key := range []string{"1", "2", "5"} { // the number keys are not view keys any more
		model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		// No number key opens a Home: neither the old numbered view nor the
		// Home panel (that is ~; the welcome names it, so the word itself is
		// on the screen).
		if got := model.View(); !strings.Contains(got, "Nothing open yet.") || strings.Contains(got, "Start here") || strings.Contains(got, "1 Home") {
			t.Errorf("%s changed the screen:\n%s", key, got)
		}
	}
}
