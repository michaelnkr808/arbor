package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests cover projects as the unit of the Agents view: adding a project
// from Home and ":project add", adopting an agent from Other, starting into
// another project, and the headings (count, worst state, folds, enter). Like
// the other Claude tests they run against the fake claude and the fake tmux,
// never the real ones.

// homeOnProject is where the project tests start: the one screen is already
// showing, so there is nothing to open.
func homeOnProject(t *testing.T, e *deskEnv) { t.Helper() }

// homeHasProject reports whether the project list has a project with this id.
func homeHasProject(m *Model, id string) bool {
	all, _ := m.ws.ListProjects()
	for _, p := range all {
		if p.ID == id {
			return true
		}
	}
	return false
}

// ---- adding a project ----

func TestHomeAddProjectGoodPath(t *testing.T) {
	e := newDeskEnv(t)
	dir := realDir(t)
	homeOnProject(t, e)
	command(e.m, "project add "+dir)
	p, ok, err := e.ws.FindProject(dir)
	if err != nil || !ok {
		t.Fatalf("the folder was not added (ok=%v err=%v) notice %q", ok, err, e.m.notice)
	}
	if !strings.HasPrefix(e.m.notice, "Added project ") {
		t.Errorf("notice = %q", e.m.notice)
	}
	if !homeHasProject(e.m, p.ID) {
		t.Error("Home was not reloaded: the new project is missing from its list")
	}
	if e.m.project.ID != e.a.ID {
		t.Error("adding a project switched to it")
	}
	if e.m.line.open() {
		t.Error("the line stayed open after enter")
	}
}

func TestHomeAddProjectRefusals(t *testing.T) {
	e := newDeskEnv(t)
	homeOnProject(t, e)
	count := func() int { all, _ := e.ws.ListProjects(); return len(all) }
	before := count()

	command(e.m, "project add "+filepath.Join(e.userHome, "no-such-folder"))
	if !strings.Contains(e.m.notice, "is not an existing folder") {
		t.Errorf("missing folder: notice = %q", e.m.notice)
	}

	command(e.m, "project add "+e.userHome)
	if !strings.Contains(e.m.notice, "home folder") {
		t.Errorf("home folder: notice = %q", e.m.notice)
	}

	command(e.m, "project add /")
	if !strings.Contains(e.m.notice, "top-level folder") {
		t.Errorf("root: notice = %q", e.m.notice)
	}

	command(e.m, "project add")
	if e.m.notice != "Usage: :project add <path>" {
		t.Errorf("empty: notice = %q", e.m.notice)
	}
	if count() != before {
		t.Errorf("a refused add changed the project list: %d -> %d", before, count())
	}
}

func TestHomeAddProjectAlreadyListed(t *testing.T) {
	e := newDeskEnv(t)
	homeOnProject(t, e)
	all, _ := e.ws.ListProjects()
	command(e.m, "project add "+e.b.Path)
	if want := e.b.Name + " is already a project"; e.m.notice != want {
		t.Errorf("notice = %q, want %q", e.m.notice, want)
	}
	if again, _ := e.ws.ListProjects(); len(again) != len(all) {
		t.Errorf("an already listed folder was added twice: %d -> %d", len(all), len(again))
	}
}

func TestColonProjectAdd(t *testing.T) {
	e := newDeskEnv(t)
	sub := filepath.Join(e.userHome, "app")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	command(e.m, "project add ~/app") // ~ is the user's home
	p, ok, _ := e.ws.FindProject(sub)
	if !ok || !strings.HasPrefix(e.m.notice, "Added project ") {
		t.Fatalf("good path: listed=%v notice %q", ok, e.m.notice)
	}
	if !homeHasProject(e.m, p.ID) {
		t.Error("Home was not reloaded after :project add")
	}

	command(e.m, "project add "+sub)
	if e.m.notice != p.Name+" is already a project" {
		t.Errorf("already listed: notice = %q", e.m.notice)
	}
	command(e.m, "project add "+filepath.Join(e.userHome, "gone"))
	if !strings.Contains(e.m.notice, "is not an existing folder") {
		t.Errorf("missing folder: notice = %q", e.m.notice)
	}
	command(e.m, "project add "+e.userHome)
	if !strings.Contains(e.m.notice, "home folder") {
		t.Errorf("refused folder: notice = %q", e.m.notice)
	}
	command(e.m, "project add")
	if e.m.notice != "Usage: :project add <path>" {
		t.Errorf("no path: notice = %q", e.m.notice)
	}
	if e.m.project.ID != e.a.ID {
		t.Error(":project add switched the open project")
	}
}

// ---- adopting an agent from Other ----

// otherAgent lists one background session in a folder that is no project and
// returns that folder; the cursor is on its row in the Agents view.
func otherAgent(t *testing.T, e *deskEnv, dir string) {
	t.Helper()
	e.listing(working("o0000001", "stray", dir))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.Inner().OtherOpen = true
	e.m.agents.PointAgentsAt("claude:o0000001")
	if row, ok := e.m.agents.CursorRow(); !ok || row.Session == nil {
		t.Fatalf("the cursor is not on the stray agent: %v", rowNames(e.m))
	}
}

// headingBefore is the heading the named row sits under.
func headingBefore(m *Model, name string) string {
	heading := ""
	for _, r := range m.agents.AgentRows() {
		if r.Head {
			heading = r.Name
		}
		if r.Name == name {
			return heading
		}
	}
	return ""
}

func TestAdoptMovesAnOtherAgentUnderItsNewProject(t *testing.T) {
	e := newDeskEnv(t)
	dir := realDir(t)
	otherAgent(t, e, dir)
	if got := headingBefore(e.m, "stray"); got != "Other" {
		t.Fatalf("before adopting, stray is under %q", got)
	}
	cmd := command(e.m, "adopt")
	if _, ok, _ := e.ws.FindProject(dir); !ok {
		t.Fatalf("a did not add the folder; notice %q", e.m.notice)
	}
	if !strings.Contains(e.m.notice, "Added project") {
		t.Errorf("notice = %q", e.m.notice)
	}
	if cmd == nil {
		t.Error("adopting did not ask for a refresh")
	}
	// Until the next poll the agent has not moved.
	if got := headingBefore(e.m, "stray"); got != "Other" {
		t.Errorf("stray moved before the poll, under %q", got)
	}
	e.m.Update(runCmdBounded(cmd)) // the poll adopting asked for
	if got, want := headingBefore(e.m, "stray"), filepath.Base(dir); got != want {
		t.Errorf("after the poll stray is under %q, want %q", got, want)
	}
	for _, r := range e.m.agents.AgentRows() {
		if r.Head && r.ProjectID == "" {
			t.Error("the Other heading is still listed with nothing under it")
		}
	}
	if !homeHasProject(e.m, e.m.agents.Inner().Groups["o0000001"].ProjectID) {
		t.Error("Home does not list the adopted project")
	}
}

func TestAdoptRefusals(t *testing.T) {
	e := newDeskEnv(t)
	otherAgent(t, e, e.userHome) // the home folder may not be a project
	command(e.m, "adopt")
	if !strings.Contains(e.m.notice, "home folder") {
		t.Errorf("home folder: notice = %q", e.m.notice)
	}
	if got := headingBefore(e.m, "stray"); got != "Other" {
		t.Errorf("a refused adopt moved the agent to %q", got)
	}

	missing := filepath.Join(e.userHome, "deleted")
	e.listing(working("o0000001", "stray", missing))
	e.poll(t)
	e.m.agents.Inner().OtherOpen = true
	e.m.agents.PointAgentsAt("claude:o0000001")
	command(e.m, "adopt")
	if !strings.Contains(e.m.notice, "is not an existing folder") {
		t.Errorf("missing folder: notice = %q", e.m.notice)
	}
}

func TestAdoptOnOtherRowsOnlyGivesANotice(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("a0000001", "mine", e.a.Path), working("o0000001", "stray", realDir(t)))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	before, _ := e.ws.ListProjects()

	e.m.agents.PointAgentsAt("claude:a0000001") // an agent in a project
	command(e.m, "adopt")
	if !strings.Contains(e.m.notice, "under Other") {
		t.Errorf("project row: notice = %q", e.m.notice)
	}
	e.m.notice = ""
	e.m.agents.PointAgentsAt("head:") // the Other heading
	command(e.m, "adopt")
	if !strings.Contains(e.m.notice, "under Other") {
		t.Errorf("heading: notice = %q", e.m.notice)
	}
	if after, _ := e.ws.ListProjects(); len(after) != len(before) {
		t.Error("a on a row that is not under Other added a project")
	}
}

func TestAdoptACodexAgentUsesItsPaneFolder(t *testing.T) {
	e := newDeskEnv(t)
	dir := realDir(t)
	e.m.agents.Inner().CodexPanes = []agentsview.CodexPane{{Name: "cx", State: agentsview.CodexIdle, Path: dir}}
	e.m.agents.Inner().OtherOpen = true
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("codex:cx")
	command(e.m, "adopt")
	if _, ok, _ := e.ws.FindProject(dir); !ok {
		t.Errorf("the pane's folder was not added; notice %q", e.m.notice)
	}
}

// ---- starting into another project ----

// twoProjects lists one agent in the open project and one in project b, and
// shows the Agents view.
func twoProjects(t *testing.T, e *deskEnv) {
	t.Helper()
	e.listing(working("a0000001", "alpha", e.a.Path), working("b0000001", "beta", e.b.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
}

func TestCOnAnotherProjectsHeadingStartsThereWithoutSwitching(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	pressC(e.m)
	if !e.m.agentPickerOpen() {
		t.Fatalf("c on a heading did not open the picker; notice %q", e.m.notice)
	}
	view := e.m.agents.PickerView()
	openMore(e.m)
	if view.Project != e.b.Name || !strings.Contains(view.Folder, filepath.Base(e.b.Path)) {
		t.Errorf("picker says project %q folder %q, want %q", view.Project, view.Folder, e.b.Name)
	}
	if text := ansi.Strip(e.m.View()); !strings.Contains(text, "Start in: "+e.b.Name) {
		t.Errorf("the picker does not say where it starts:\n%s", text)
	}
	for _, c := range e.m.agents.Inner().Picker.Choices {
		if strings.HasPrefix(c.Label(), "Model:") || strings.HasPrefix(c.Label(), "Permissions:") {
			continue // the model and permissions lines start nothing
		}
		opts, problem := e.m.agents.AgentOptions(c, "n1")
		if problem != "" || opts.Dir != e.b.Path {
			t.Errorf("%s: Dir = %q (problem %q), want %q", c.Label(), opts.Dir, problem, e.b.Path)
		}
	}
	if e.m.project.ID != e.a.ID {
		t.Error("c on another project's heading switched the open project")
	}
}

func TestCOnAnotherProjectsRowStartsTheTmuxAgentThere(t *testing.T) {
	e := newDeskEnv(t)
	e.agentRoles(t)
	twoProjects(t, e)
	e.m.agents.PointAgentsAt("claude:b0000001")
	pickAgent(t, e.m, "Lead")
	started := only[agentsview.AgentStartedMsg](t, nameAndStartAt(t, e.m, "bee-lead", e.b.Path))
	if started.Err != nil || started.ProjectID != e.b.ID {
		t.Fatalf("started = %+v", started)
	}
	calls := e.tmuxCallsNamed(t, "new-session")
	if len(calls) != 1 {
		t.Fatalf("new-session calls = %v", calls)
	}
	var dir string
	for i, a := range calls[0] {
		if a == "-c" && i+1 < len(calls[0]) {
			dir = calls[0][i+1]
		}
	}
	if dir != e.b.Path {
		t.Errorf("tmux started in %q, want %q", dir, e.b.Path)
	}
	if e.m.project.ID != e.a.ID {
		t.Error("the open project changed")
	}
}

// c on a row of the window's own project starts there the way it does in any
// project: the target is that project, named like any other.
func TestCOnTheWindowsOwnProjectTargetsItLikeAnyOther(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	e.m.agents.PointAgentsAt("claude:a0000001")
	pressC(e.m)
	if p := e.m.agents.Inner().Picker; p == nil || p.Target.Id != e.a.ID || p.Target.Dir != e.a.Path {
		t.Errorf("c on the window's own project's row: %+v", p)
	}
	if got := e.m.agents.PickerView(); got.Project != e.a.Name || !strings.Contains(got.Folder, filepath.Base(e.a.Path)) {
		t.Errorf("picker view = %+v", got)
	}
	openMore(e.m)
	press(e.m, "esc")
}

func TestCOnOtherAsksToAdoptFirst(t *testing.T) {
	e := newDeskEnv(t)
	otherAgent(t, e, realDir(t))
	pressC(e.m)
	if e.m.agentPickerOpen() || !strings.Contains(e.m.notice, ":adopt") {
		t.Errorf("c on an Other row: picker %v, notice %q", e.m.agentPickerOpen(), e.m.notice)
	}
}

// ---- headings ----

func TestHeadingShowsCountAndWorstState(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(
		working("a0000001", "alpha", e.a.Path),
		blocked("a0000002", "bravo", e.a.Path),
		finished("a0000003", "charlie", e.a.Path),
		finished("b0000001", "delta", e.b.Path),
	)
	e.poll(t)
	goView(e.m, common.ViewAgents)
	summaries := map[string]string{}
	for _, r := range e.m.agents.AgentRows() {
		if r.Head {
			summaries[r.ProjectID] = r.Summary
		}
	}
	if got := summaries[e.a.ID]; got != "3 agents · needs you" {
		t.Errorf("open project heading = %q", got)
	}
	if got := summaries[e.b.ID]; got != "1 agent · finished" {
		t.Errorf("project b heading = %q", got)
	}
	// Only a working agent: working wins over a finished one.
	e.listing(working("a0000001", "alpha", e.a.Path), finished("a0000003", "charlie", e.a.Path))
	e.poll(t)
	for _, r := range e.m.agents.AgentRows() {
		if r.Head && r.ProjectID == e.a.ID && r.Summary != "2 agents · working" {
			t.Errorf("heading = %q, want 2 agents · working", r.Summary)
		}
	}
	// Idle sits between working and finished.
	e.listing(fakeSession{ID: "a0000009", Name: "idle one", Cwd: e.a.Path, State: "done", Status: "idle"})
	e.poll(t)
	if got := e.m.agents.AgentRows()[0].Summary; got == "" {
		t.Error("an idle-only project has no summary")
	}
}

// Every listed project shows its heading, agents or not, with no note under
// an empty one and no "This project". Personal shows only with agents.
func TestEveryListedProjectShowsItsHeadingAndNoneIsThisProject(t *testing.T) {
	e := newDeskEnv(t)
	c, err := e.ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	e.listing(working("b0000001", "beta", e.b.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	heads := map[string]bool{}
	for _, r := range e.m.agents.AgentRows() {
		if r.Head {
			heads[r.ProjectID] = true
			if strings.HasPrefix(r.Name, "This project") {
				t.Errorf("a heading says This project: %+v", r)
			}
		}
		if r.Header && !r.Head && strings.Contains(r.Name, "nothing running") {
			t.Errorf("an empty project has a note row: %+v", r)
		}
	}
	for _, p := range []workspace.Project{e.a, e.b, c} {
		if !heads[p.ID] {
			t.Errorf("%s has no heading: %v", p.Name, rowNames(e.m))
		}
	}
	if heads[workspace.PersonalID] {
		t.Errorf("Personal, with no agents, has a heading: %v", rowNames(e.m))
	}
}

func TestHeadingsAreSelectableAndTheCursorStartsOnAnAgent(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	rows := e.m.agents.AgentRows()
	i := e.m.agents.CursorIndex(rows)
	if i < 0 || rows[i].Head {
		t.Fatalf("the cursor starts on %+v, want an agent row", rows[i])
	}
	// k walks up onto the heading, then stays.
	press(e.m, "k")
	press(e.m, "k")
	if row, _ := e.m.agents.CursorRow(); !row.Head {
		t.Errorf("k did not reach the heading: %+v", row)
	}
	press(e.m, "j")
	if row, _ := e.m.agents.CursorRow(); row.Head {
		t.Error("j stayed on the heading")
	}
	// With no agents at all the cursor may rest on the heading.
	e.listing()
	for range 4 {
		e.poll(t)
	}
	if j := agentsview.NearestSelectable(e.m.agents.AgentRows(), 0); j != 0 {
		t.Errorf("agentsview.NearestSelectable = %d, want the heading at 0", j)
	}
}

func TestFoldFromARowMovesTheCursorToTheHeading(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	e.m.agents.PointAgentsAt("claude:b0000001")
	pressAll(e.m, "z", "c")
	row, ok := e.m.agents.CursorRow()
	if !ok || !row.Head || row.ProjectID != e.b.ID {
		t.Errorf("after zc the cursor is on %+v (ok=%v), want project b's heading", row, ok)
	}
}

func TestFoldKeysWorkWithVimModeOffAndOtherKeysCancel(t *testing.T) {
	settings := keys.DefaultSettings()
	settings.Vim = false
	e := newHomeEnv(t, true, settings)
	e.listing(working("a0000001", "alpha", e.a.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	pressAll(e.m, "z", "c")
	if !e.m.agents.Inner().Folded[e.a.ID] {
		t.Fatal("zc with vim mode off did not fold")
	}
	pressAll(e.m, "z", "x") // x is not a fold key: nothing happens, and x does not kill
	pressAll(e.m, "z", "o")
	if e.m.agents.Inner().Folded[e.a.ID] {
		t.Error("zo with vim mode off did not open")
	}
}

func TestFoldsAreForgottenOnANewRun(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	pressAll(e.m, "z", "c")
	e.m.EnableClaude(e.client()) // what a fresh start does
	if len(e.m.agents.Inner().Folded) != 0 {
		t.Error("fold state survived a new run")
	}
}

func TestEnterOnAHeadingJumpsToTheAgentThatNeedsYouFirst(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("a0000001", "alpha", e.a.Path), blocked("a0000002", "bravo", e.a.Path),
		finished("a0000003", "charlie", e.a.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	press(e.m, "enter")
	row, ok := e.m.agents.CursorRow()
	if !ok || row.Name != "bravo" {
		t.Fatalf("enter on the heading landed on %+v, want bravo (needs you)", row)
	}
	// The cursor only lands on the agent; nothing is opened by that.
	if strings.Contains(e.m.notice, "Press enter again") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestEnterOnAHeadingFallsBackToWorkingThenIdle(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(finished("a0000003", "charlie", e.a.Path), working("a0000001", "alpha", e.a.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	press(e.m, "enter")
	if row, _ := e.m.agents.CursorRow(); row.Name != "alpha" {
		t.Errorf("landed on %q, want alpha (working)", row.Name)
	}
}

func TestEnterOnAFoldedHeadingOpensItAndJumps(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	pressAll(e.m, "z", "c")
	press(e.m, "enter")
	if e.m.agents.Inner().Folded[e.b.ID] {
		t.Error("the project stayed folded")
	}
	if row, _ := e.m.agents.CursorRow(); row.Name != "beta" {
		t.Errorf("landed on %+v, want beta", row)
	}
}

func TestEnterOnAnEmptyHeadingSaysSo(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("b0000001", "beta", e.b.Path))
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	press(e.m, "enter")
	if !strings.Contains(e.m.notice, "Nothing in") {
		t.Errorf("notice = %q", e.m.notice)
	}
}

func TestAddProjectKeepsTheSwitchersBehaviour(t *testing.T) {
	e := newDeskEnv(t)
	dir := realDir(t)
	command(e.m, "project")
	press(e.m, "a")
	typeText(e.m, dir)
	pressK(e.m, "enter")
	if _, ok, _ := e.ws.FindProject(dir); !ok || e.m.switcher == nil || e.m.switcher.mode != 0 {
		t.Errorf("the switcher's a: listed=%v switcher=%+v", ok, e.m.switcher)
	}
	press(e.m, "a")
	typeText(e.m, filepath.Join(dir, "nope"))
	pressK(e.m, "enter")
	if !strings.Contains(e.m.switcher.message, "is not an existing folder") || e.m.switcher.mode == 0 {
		t.Errorf("a missing folder should keep the input open with a message: %+v", e.m.switcher)
	}
}
