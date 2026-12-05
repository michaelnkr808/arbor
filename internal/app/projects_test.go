package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// projectEnv is a model with a real (temporary) Arbor home and two
// project folders, A and B. Project A is open.
type projectEnv struct {
	m        *Model
	ws       *workspace.Workspace
	a, b     workspace.Project
	userHome string
}

func newProjectEnv(t *testing.T) *projectEnv {
	t.Helper()
	ws := workspace.Open(t.TempDir())
	env := &projectEnv{ws: ws, userHome: realDir(t)}
	var err error
	if env.a, err = ws.AddProject(realDir(t)); err != nil {
		t.Fatal(err)
	}
	if env.b, err = ws.AddProject(realDir(t)); err != nil {
		t.Fatal(err)
	}
	for _, p := range []*workspace.Project{&env.a, &env.b} {
		if err := ws.RenameProject(p.ID, "proj-"+p.ID[:3]); err != nil {
			t.Fatal(err)
		}
		p.Name = "proj-" + p.ID[:3]
	}
	env.m = openModel(t, ws, env.a, env.userHome)
	autoClock(env.m) // a panel takes keys once it has been on screen a moment
	send(env.m, tea.WindowSizeMsg{Width: 140, Height: 30})
	return env
}

// openModel builds a model on project p of the Arbor home ws the way
// cmd/arbor's buildModel does: p's saved tree and the default settings, saved
// in ws's home folder. The daily-log lock it may take is given back when the
// test ends.
func openModel(t *testing.T, ws *workspace.Workspace, p workspace.Project, userHome string) *Model {
	t.Helper()
	return openModelWith(t, ws, p, userHome, quietSettings(), filepath.Join(ws.Home(), "settings.json"))
}

// quietSettings are the settings a test model starts with: the defaults, with
// the background work no test asks for turned off (the team files, the tmux
// sweep and the quiet check), as TestMain turns off the inbox's reads. A test
// that wants one turns it on.
func quietSettings() keys.Settings {
	s := keys.DefaultSettings()
	s.TeamOff, s.SweepOff, s.QuietMinutes = true, true, 0
	return s
}

// openModelWith is openModel with the settings and the file they are saved in.
func openModelWith(t *testing.T, ws *workspace.Workspace, p workspace.Project, userHome string, settings keys.Settings, settingsPath string) *Model {
	t.Helper()
	manager, err := OpenTree(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	m := New(manager, ws.SessionPath(p.ID), Home{Workspace: ws, Project: p, UserHome: userHome}, settings, settingsPath)
	t.Cleanup(m.releaseLogRole)
	// A test model never reaches a real model: the real factory would run the
	// claude program on PATH. A test that wants answers puts its own fake in.
	m.tv.Factory = func(string, string, string) (llm.Provider, error) { return nil, errors.New("no model in tests") }
	return m
}

// newHomeModel is a model on Personal in a fresh Arbor home, with the given
// settings saved at settingsPath: for a test that needs no projects.
func newHomeModel(t *testing.T, settings keys.Settings, settingsPath string) *Model {
	t.Helper()
	return openModelWith(t, workspace.Open(t.TempDir()), PersonalProject(), realDir(t), settings, settingsPath)
}

// realDir makes a temporary folder and returns its symlink-free path.
func realDir(t *testing.T) string {
	t.Helper()
	p, err := workspace.CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// pressAll sends each named key in turn.
func pressAll(m *Model, names ...string) {
	for _, n := range names {
		press(m, n)
	}
}

// openSwitcherOn opens the switcher and moves the cursor to the project.
func openSwitcherOn(t *testing.T, m *Model, id string) {
	t.Helper()
	command(m, "project")
	if !m.switcherOpen() {
		t.Fatal("o did not open the switcher")
	}
	for i, p := range m.switcher.projects {
		if p.ID == id {
			m.switcher.cursor = i
			return
		}
	}
	t.Fatalf("project %q is not in the switcher", id)
}

// ownProjectIs makes p the window's own project, as if Arbor had been started
// in p's folder (rehomeTo, the step removing that project takes): no project
// is "open" on screen, so there is no key for it.
func ownProjectIs(t *testing.T, m *Model, p workspace.Project) {
	t.Helper()
	if err := m.rehomeTo(p); err != nil {
		t.Fatal(err)
	}
}

// switchViaUI is Enter on a project of the Projects page: the list's cursor
// goes to that project's heading.
func switchViaUI(t *testing.T, m *Model, id string) {
	t.Helper()
	openSwitcherOn(t, m, id)
	press(m, "enter")
}

// agentNames are the names of the agent links in a tree, in no fixed order.
func agentNames(state *tree.TreeState) []string {
	var names []string
	for _, n := range state.Nodes {
		if n.Type == tree.NodeAgent {
			names = append(names, n.ClaudeName)
		}
	}
	return names
}

// savedAgentNames are the names of the agent links saved in a session file.
func savedAgentNames(t *testing.T, path string) []string {
	t.Helper()
	state, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return agentNames(state)
}

// Enter on the Projects page goes to that project on the list: the page
// closes and the list's cursor is on its heading. Nothing switches: the
// window's own project, its tree and the notice stay.
func TestEnterOnProjectsPageGoesToTheProjectOnTheList(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	addClaudeNode(t, m, "aaaa1111", "hello-from-a", "")
	switchViaUI(t, m, env.b.ID)
	if m.switcherOpen() {
		t.Fatal("Enter left the Projects page open")
	}
	if m.ProjectID() != env.a.ID {
		t.Errorf("Enter switched the window's project to %q", m.ProjectID())
	}
	if got := agentNames(m.tree.State()); len(got) != 1 || got[0] != "hello-from-a" {
		t.Errorf("the window's tree changed: %+v", got)
	}
	if row, ok := m.agents.CursorRow(); !ok || !row.Head || row.ProjectID != env.b.ID {
		t.Errorf("the cursor is on %+v, want B's heading", row)
	}
	if strings.Contains(m.statusMessage(), "Switched") {
		t.Errorf("status = %q", m.statusMessage())
	}
}

// Removing the project the window was started in takes it off the list like
// any other project; the window's own project becomes Personal, quietly. A
// failed save keeps everything where it was.
func TestRemovingTheWindowsOwnProjectRehomesToPersonal(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	addClaudeNode(t, m, "aaaa1111", "kept-in-a", "")
	openSwitcherOn(t, m, env.a.ID)
	press(m, "d")
	if m.switcher.mode != ui.SwitchConfirm {
		t.Fatalf("d on the window's own project was refused: %q", m.switcher.message)
	}
	press(m, "y")
	if projects, _ := env.ws.ListProjects(); len(projects) != 2 {
		t.Errorf("A should be off the list: %+v", projects)
	}
	if m.ProjectID() != workspace.PersonalID {
		t.Errorf("the window's project is %q, want Personal", m.ProjectID())
	}
	if saved := savedAgentNames(t, env.ws.SessionPath(env.a.ID)); len(saved) != 1 || saved[0] != "kept-in-a" {
		t.Errorf("A's records were not saved before it went: %+v", saved)
	}
}

func TestFailedSaveKeepsTheWindowsProjectListed(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	addClaudeNode(t, m, "pppp1111", "precious", "")
	// A path below a regular file can never be written.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m.savePath = filepath.Join(blocker, "session.json")
	openSwitcherOn(t, m, env.a.ID)
	pressAll(m, "d", "y")
	if m.ProjectID() != env.a.ID {
		t.Fatalf("rehomed to %q although the save failed", m.ProjectID())
	}
	if projects, _ := env.ws.ListProjects(); len(projects) != 3 {
		t.Errorf("A was removed although its save failed: %+v", projects)
	}
	if got := agentNames(m.tree.State()); len(got) != 1 || got[0] != "precious" {
		t.Errorf("the window's tree changed: %+v", got)
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "could not save") {
		t.Errorf("the save error should be shown:\n%s", view)
	}
}

// The Projects page lists the projects in the list's one order, by name,
// Personal among them; the window's own project is not marked or put first.
func TestProjectsPageListsByName(t *testing.T) {
	env := newProjectEnv(t)
	for id, name := range map[string]string{env.a.ID: "zeta", env.b.ID: "alpha"} {
		if err := env.ws.RenameProject(id, name); err != nil {
			t.Fatal(err)
		}
	}
	command(env.m, "project")
	var got []string
	for _, p := range env.m.switcher.projects {
		got = append(got, p.Name)
	}
	if strings.Join(got, ",") != "alpha,Personal,zeta" {
		t.Errorf("order = %v", got)
	}
	view := ansi.Strip(env.m.View())
	if !strings.Contains(view, "no folder") || strings.Contains(view, "●") {
		t.Errorf("projects page:\n%s", view)
	}
}

func TestSwitcherShowsHomeAsTilde(t *testing.T) {
	env := newProjectEnv(t)
	inHome := filepath.Join(env.userHome, "code", "app")
	if err := os.MkdirAll(inHome, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := env.ws.AddProject(inHome); err != nil {
		t.Fatal(err)
	}
	command(env.m, "project")
	if view := ansi.Strip(env.m.View()); !strings.Contains(view, "~/code/app") {
		t.Errorf("home should show as ~:\n%s", view)
	}
	if got := common.DisplayPath(env.userHome, env.userHome); got != "~" {
		t.Errorf("home itself = %q", got)
	}
	if got := common.DisplayPath(env.userHome+"-other", env.userHome); strings.HasPrefix(got, "~") {
		t.Errorf("a sibling folder must not be shortened: %q", got)
	}
}

func TestSwitcherEscClosesAndKeysDoNotLeakToTree(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	_, _ = m.tree.AddAgentNode(m.tree.Root().ID, "kid", tree.NodeAgent, "")
	before := m.cursorID
	command(m, "project")
	pressAll(m, "j", "x", "q") // q must not quit, x must not kill, j moves the switcher only
	if m.cursorID != before {
		t.Error("the tree cursor moved while the switcher was open")
	}
	press(m, "esc")
	if m.switcherOpen() {
		t.Error("esc should close the switcher")
	}
}

func typeInto(m *Model, text string) {
	for _, r := range text {
		press(m, string(r))
	}
}

func TestAddFolderFromSwitcher(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	dir := filepath.Join(env.userHome, "newproj")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	command(m, "project")
	press(m, "a")
	typeInto(m, "~/newproj")
	press(m, "enter")

	found, ok, err := env.ws.FindProject(dir)
	if err != nil || !ok {
		t.Fatalf("folder not added (~ should expand): ok=%v err=%v", ok, err)
	}
	if m.switcher.selected().ID != found.ID {
		t.Error("the cursor should land on the new project")
	}
	if m.ProjectID() != env.a.ID {
		t.Error("adding must not switch")
	}
}

func TestAddFolderRejectsMissingAndNonFolders(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	file := filepath.Join(env.userHome, "afile")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{filepath.Join(env.userHome, "missing"), file, ""} {
		command(m, "project")
		press(m, "a")
		typeInto(m, bad)
		press(m, "enter")
		if m.switcher.mode == ui.SwitchList || m.switcher.message == "" {
			t.Errorf("%q should be refused and stay in the input (mode %v, message %q)", bad, m.switcher.mode, m.switcher.message)
		}
		press(m, "esc")
		press(m, "esc")
	}
	if projects, _ := env.ws.ListProjects(); len(projects) != 3 {
		t.Errorf("nothing should have been added: %+v", projects)
	}
}

func TestRenameFromSwitcher(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	openSwitcherOn(t, m, env.a.ID)
	press(m, "r")
	m.switcher.input.SetValue("Renamed")
	press(m, "enter")
	projects, _ := env.ws.ListProjects()
	names := map[string]string{}
	for _, p := range projects {
		names[p.ID] = p.Name
	}
	if names[env.a.ID] != "Renamed" {
		t.Errorf("name on disk = %q", names[env.a.ID])
	}
	if m.projectName() != "Renamed" {
		t.Errorf("open project name = %q", m.projectName())
	}
}

func TestPersonalCannotBeRenamed(t *testing.T) {
	env := newProjectEnv(t)
	openSwitcherOn(t, env.m, workspace.PersonalID)
	press(env.m, "r")
	if env.m.switcher.mode != ui.SwitchList || !strings.Contains(env.m.switcher.message, "Personal") {
		t.Errorf("mode %v message %q", env.m.switcher.mode, env.m.switcher.message)
	}
}

func TestRemoveAsksThenRemovesButKeepsData(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	if err := tree.Save(env.ws.SessionPath(env.b.ID), tree.NewManager("B data").State()); err != nil {
		t.Fatal(err)
	}
	openSwitcherOn(t, m, env.b.ID)
	press(m, "d")
	press(m, "n") // cancels
	if projects, _ := env.ws.ListProjects(); len(projects) != 3 {
		t.Fatal("n should cancel the removal")
	}
	press(m, "d")
	press(m, "y")
	projects, _ := env.ws.ListProjects()
	if len(projects) != 2 {
		t.Fatalf("B should be off the list: %+v", projects)
	}
	if _, err := os.Stat(env.ws.SessionPath(env.b.ID)); err != nil {
		t.Errorf("the data must stay on disk: %v", err)
	}
}

func TestPersonalCannotBeRemoved(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	openSwitcherOn(t, m, workspace.PersonalID)
	press(m, "d")
	if m.switcher.mode != ui.SwitchList || m.switcher.message == "" {
		t.Errorf("Personal: should be refused with a message (mode %v)", m.switcher.mode)
	}
	if projects, _ := env.ws.ListProjects(); len(projects) != 3 {
		t.Errorf("nothing should be removed: %+v", projects)
	}
}

// Before the user moves, the cursor starts on the first agent that needs you,
// in any project; with none, on the first agent; with none, on the first
// project's heading. (It started in the window's own project, the old "open
// project", whatever waited elsewhere.)
func TestCursorStartsOnWhoNeedsYouInAnyProject(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("a0000001", "alpha-work", e.a.Path), blocked("b0000001", "beta-asks", e.b.Path))
	e.poll(t)
	if row, ok := e.m.agents.CursorRow(); !ok || row.Name != "beta-asks" {
		t.Errorf("the cursor starts on %q, want beta-asks, who needs you", row.Name)
	}

	idle := newDeskEnv(t)
	idle.listing(working("b0000002", "beta-work", idle.b.Path))
	idle.poll(t)
	if row, ok := idle.m.agents.CursorRow(); !ok || row.Name != "beta-work" {
		t.Errorf("with nobody waiting the cursor starts on %q, want the first agent", row.Name)
	}

	none := newDeskEnv(t)
	none.listing()
	none.poll(t)
	first := ""
	for _, r := range none.m.agents.AgentRows() {
		if r.Head {
			first = r.Key
			break
		}
	}
	if row, ok := none.m.agents.CursorRow(); !ok || row.Key != first {
		t.Errorf("with no agents the cursor starts on %q, want the first project's heading %q", row.Key, first)
	}
}

// c on the Projects page starts an agent in that project: the page closes
// and the picker opens with that project as the target.
func TestCOnTheProjectsPageStartsAnAgentThere(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	openSwitcherOn(t, e.m, e.b.ID)
	press(e.m, "c")
	if e.m.switcherOpen() {
		t.Fatal("c left the Projects page open")
	}
	if p := e.m.agents.Inner().Picker; p == nil || p.Target.Id != e.b.ID || p.Target.Dir != e.b.Path {
		t.Fatalf("c on b: picker %+v, notice %q", p, e.m.notice)
	}
	if e.m.ProjectID() != e.a.ID {
		t.Errorf("c changed the window's project to %q", e.m.ProjectID())
	}
}

// :project add lists the new project on the list at once, with its heading,
// and the cursor goes to it (it only showed once it was picked).
func TestColonProjectAddListsTheNewProjectAtOnce(t *testing.T) {
	e := newDeskEnv(t)
	e.listing()
	e.poll(t)
	dir := realDir(t)
	command(e.m, "project add "+dir)
	added, ok, err := e.ws.FindProject(dir)
	if err != nil || !ok {
		t.Fatalf("not added: %v; notice %q", err, e.m.notice)
	}
	if row, ok := e.m.agents.CursorRow(); !ok || !row.Head || row.ProjectID != added.ID {
		t.Errorf("the cursor is on %+v, want the new project's heading; rows %v", row, rowNames(e.m))
	}
}

// A removed project leaves the list at once, not only after the next poll.
func TestRemovedProjectLeavesTheListAtOnce(t *testing.T) {
	e := newDeskEnv(t)
	e.listing()
	e.poll(t)
	openSwitcherOn(t, e.m, e.b.ID)
	pressAll(e.m, "d", "y")
	for _, r := range e.m.agents.AgentRows() {
		if r.Head && r.ProjectID == e.b.ID {
			t.Errorf("the removed project still has a heading: %v", rowNames(e.m))
		}
	}
}

// When the list can't be written, removing the window's own project fails and
// the window keeps it as its own project (the rehome to Personal is undone).
func TestFailedRemovalOfTheWindowsProjectUndoesTheRehome(t *testing.T) {
	env := newProjectEnv(t)
	m := env.m
	openSwitcherOn(t, m, env.a.ID)
	if err := os.Chmod(env.ws.Home(), 0o500); err != nil { // projects.json can't be replaced
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(env.ws.Home(), 0o700) })
	pressAll(m, "d", "y")
	if projects, _ := env.ws.ListProjects(); len(projects) != 3 {
		t.Skipf("the list was written anyway (running as root?): %+v", projects)
	}
	if m.ProjectID() != env.a.ID {
		t.Errorf("the window's project is %q after a failed removal, want %q", m.ProjectID(), env.a.ID)
	}
	if m.switcher == nil || m.switcher.message == "" {
		t.Error("the failure is not shown")
	}
}

// While another window holds the window's own project, removing it is refused
// in words: a result waiting for its lock would have no project left to be
// recorded in.
func TestRemovingTheWindowsOwnProjectWhileHeldElsewhereIsRefused(t *testing.T) {
	env := newProjectEnv(t)
	held, err := workspace.Open(env.ws.Home()).LockProject(env.a.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	m := env.m
	openSwitcherOn(t, m, env.a.ID)
	press(m, "d")
	if m.switcher == nil || !strings.Contains(m.switcher.message, "can't be removed now") {
		t.Fatal("d on the held project gave no plain reason")
	}
	press(m, "y") // no question was asked, so y does nothing
	if projects, _ := env.ws.ListProjects(); len(projects) != 3 {
		t.Errorf("the held project was removed: %+v", projects)
	}
	if m.ProjectID() != env.a.ID {
		t.Errorf("the window's project is %q, want %q", m.ProjectID(), env.a.ID)
	}
}

// The remove question on the Projects page says what leaving the list does to
// the project's agents (it still said only "its data stays on
// disk").
func TestTheRemoveQuestionSaysWhereTheAgentsGo(t *testing.T) {
	env := newProjectEnv(t)
	openSwitcherOn(t, env.m, env.b.ID)
	press(env.m, "d")
	page := strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(env.m.View()), "│", " ")), " ")
	for _, want := range []string{"Remove " + env.b.Name + " from the list? y/n", "running agents move to Other", "until the folder is added again"} {
		if !strings.Contains(page, want) {
			t.Errorf("the question lacks %q:\n%s", want, page)
		}
	}
	if strings.Contains(page, "its data stays on disk") {
		t.Errorf("the old wording is still there:\n%s", page)
	}
}

// c on Personal is refused on the Projects page itself, which stays open.
func TestCOnPersonalIsRefusedOnThePage(t *testing.T) {
	env := newProjectEnv(t)
	openSwitcherOn(t, env.m, workspace.PersonalID)
	press(env.m, "c")
	if !env.m.switcherOpen() || !strings.Contains(env.m.switcher.message, "Personal has no folder") {
		t.Errorf("page open %v, notice %q", env.m.switcherOpen(), env.m.notice)
	}
}

// With the cursor in no project, :brief, :team, :team refresh
// and c refuse in words naming the Projects page, instead of
// acting on the project Arbor was started in, which nothing on screen shows.
func TestProjectCommandsRefuseWithTheCursorInNoProject(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	e.listing(working("c0000001", "stray", "/nowhere/at/all"))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.Inner().OtherOpen = true
	e.m.agents.PointAgentsAt("claude:c0000001")
	if row, ok := e.m.agents.CursorRow(); !ok || row.ProjectID != "" {
		t.Fatalf("the cursor is not on the agent under Other: %v", rowNames(e.m))
	}
	for _, word := range []string{"brief", "team", "team refresh"} {
		e.m.notice = ""
		command(e.m, word)
		if e.m.oneOverlayOpen() || !strings.Contains(e.m.notice, ":project") {
			t.Errorf(":%s under Other: overlay %v, notice %q", word, e.m.oneOverlayOpen(), e.m.notice)
		}
		e.m.closeOverlay()
	}
	command(e.m, "close")
	if !strings.Contains(e.m.notice, "in no project") || e.m.closing.phase != closeNone {
		t.Errorf(":close under Other: notice %q", e.m.notice)
	}
	e.m.agents.Inner().CursorKey = "gone"
	pressC(e.m)
	if e.m.agentPickerOpen() || !strings.Contains(e.m.notice, ":project") {
		t.Errorf("c with nothing under the cursor: picker %v, notice %q", e.m.agentPickerOpen(), e.m.notice)
	}
}
