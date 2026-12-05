package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// groupScene is a folder of projects with one manager: the open project A
// (drawn as "parent") holds app and api, app holds core (two levels), and B
// ("other-project") is a project of its own. api is folded.
type groupScene struct {
	*deskEnv
	app, api, core workspace.Project
}

func newGroupScene(t *testing.T, w, h int) *groupScene {
	t.Helper()
	e := newDeskEnv(t)
	sc := &groupScene{deskEnv: e}
	add := func(rel string) workspace.Project {
		dir := filepath.Join(e.a.Path, rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		p, err := e.ws.AddProject(dir)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	sc.app, sc.api, sc.core = add("app"), add("api"), add(filepath.Join("app", "core"))
	if err := e.ws.RenameProject(e.b.ID, "other-project"); err != nil {
		t.Fatal(err)
	}
	if err := e.ws.RenameProject(e.a.ID, "parent"); err != nil {
		t.Fatal(err)
	}
	e.a.Name, e.m.project.Name = "parent", "parent"
	e.listing(
		working("g0000001", "manager", e.a.Path),
		blocked("g0000002", "fix-login", sc.app.Path),
		working("g0000003", "new-settings", sc.app.Path),
		working("g0000004", "api-one", sc.api.Path),
		working("g0000005", "api-two", sc.api.Path),
		working("g0000006", "core-agent", sc.core.Path),
		working("g0000007", "cleanup", e.b.Path),
	)
	e.poll(t)
	autoClock(e.m)
	e.m.agents.Inner().Folded = map[string]bool{sc.api.ID: true}
	e.m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	e.m.showViewRaw(common.ViewAgents)
	return sc
}

// screen is the drawn screen, without colours.
func (sc *groupScene) screen() string { return oneScreenText(sc.m) }

// lineOf is the first drawn line that holds text.
func lineOf(screen, text string) string {
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}

// headingIndent is how far in the list a heading's name starts: the first
// line whose list cell begins with the name. -1 when there is none.
func headingIndent(screen, name string) int {
	for _, l := range strings.Split(screen, "\n") {
		_, cell, ok := strings.Cut(l, "│")
		if !ok {
			continue
		}
		trimmed := strings.TrimLeft(cell, " ")
		if strings.HasPrefix(trimmed, name+" ") {
			return len(cell) - len(trimmed)
		}
	}
	return -1
}

// The list draws a child's heading and rows under its parent, one step in per
// level, at 30, 40 and 60 columns of list, and a narrow list keeps the names.
func TestGroupsGoldenScreens(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 30}, {160, 45}} {
		w, h := size[0], size[1]
		sc := newGroupScene(t, w, h)
		screen := sc.screen()
		for i, l := range strings.Split(screen, "\n") {
			if ansi.StringWidth(l) > w {
				t.Errorf("%dx%d: row %d is %d wide: %q", w, h, i, ansi.StringWidth(l), l)
			}
		}
		for _, want := range []string{"fix-login", "new-settings", "core-agent", "manager", "cleanup", "▸ api", "other-project"} {
			if !strings.Contains(screen, want) {
				t.Errorf("%dx%d: no %q:\n%s", w, h, want, screen)
			}
		}
		if strings.Contains(screen, "api-one") {
			t.Errorf("%dx%d: the folded child shows its agents:\n%s", w, h, screen)
		}
		// Order: the projects by name (other-project before parent: the window's
		// own project is not put first), then inside parent its own agent, then
		// its children by name (api, folded, then app with its agents and core
		// one level deeper).
		order := []string{"other-project", "cleanup", "manager", "▸ api", " app", "new-settings", " core", "core-agent"}
		last := -1
		lines := strings.Split(screen, "\n")
		for _, want := range order {
			at := -1
			for i := last + 1; i < len(lines); i++ {
				if strings.Contains(lines[i], want) {
					at = i
					break
				}
			}
			if at < 0 {
				t.Fatalf("%dx%d: %q is missing or out of order:\n%s", w, h, want, screen)
			}
			last = at
		}
		// One step in per level: core's heading deeper than app's, app's deeper than parent's.
		parentAt, appAt, coreAt := headingIndent(screen, "parent"), headingIndent(screen, "app"), headingIndent(screen, "core")
		if !(parentAt < appAt && appAt < coreAt) {
			t.Errorf("%dx%d: headings at %d, %d, %d; want each level further in:\n%s", w, h, parentAt, appAt, coreAt, screen)
		}
		checkOneGolden(t, fmt.Sprintf("groups_%dx%d", w, h), screen)
	}
}

// The parent's heading counts everything inside it, so a folded group still
// says someone inside waits; a child counts only its own.
func TestGroupParentHeadingCountsItsChildren(t *testing.T) {
	sc := newGroupScene(t, 120, 30)
	rows := sc.m.agents.AgentRows()
	sum := map[string]agentsview.Row{}
	for _, r := range rows {
		if r.Head {
			sum[r.ProjectID] = r
		}
	}
	if p := sum[sc.a.ID]; !strings.HasPrefix(p.Summary, "6 agents") || !strings.Contains(p.Summary, "needs you") || !p.Warn {
		t.Errorf("parent heading: %q (warn %v), want 6 agents and needs you", p.Summary, p.Warn)
	}
	if a := sum[sc.app.ID]; !strings.HasPrefix(a.Summary, "3 agents") {
		t.Errorf("app heading: %q, want its 2 agents and core's 1", a.Summary)
	}
	if c := sum[sc.core.ID]; !strings.HasPrefix(c.Summary, "1 agent ") {
		t.Errorf("core heading: %q", c.Summary)
	}
	if a := sum[sc.api.ID]; !strings.HasPrefix(a.Summary, "2 agents") || a.Warn {
		t.Errorf("api heading: %q", a.Summary)
	}
	// Folding the parent hides its children's headings too; its line says someone waits.
	sc.m.agents.PointAgentsAt("head:" + sc.a.ID)
	press(sc.m, "z")
	press(sc.m, "a")
	if sc.m.agents.Inner().Folded[sc.a.ID] != true {
		pressK(sc.m, "z", "a")
	}
	screen := sc.screen()
	for _, gone := range []string{" app", "▸ api", "core", "fix-login", "manager"} {
		if strings.Contains(screen, gone) {
			t.Errorf("a folded parent still shows %q:\n%s", gone, screen)
		}
	}
	if l := lineOf(screen, "▸ parent"); !strings.Contains(l, "needs you") {
		t.Errorf("the folded parent's line does not say someone waits: %q\n%s", l, screen)
	}
}

// Moving the cursor and searching never land on a row hidden by a folded
// parent.
func TestGroupCursorAndSearchSkipHiddenRows(t *testing.T) {
	sc := newGroupScene(t, 120, 30)
	m := sc.m
	m.agents.Inner().Folded[sc.app.ID] = true // app folded: core and app's agents are hidden
	hidden := func(r agentsview.Row) bool {
		return r.ProjectID == sc.core.ID || (r.ProjectID == sc.app.ID && !r.Head)
	}
	m.agents.PointAgentsAt("head:" + sc.a.ID)
	for i := 0; i < 20; i++ {
		press(m, "j")
		if r, ok := m.agents.CursorRow(); ok && hidden(r) {
			t.Fatalf("j landed on the hidden row %q", r.Name)
		}
	}
	for i := 0; i < 20; i++ {
		press(m, "k")
		if r, ok := m.agents.CursorRow(); ok && hidden(r) {
			t.Fatalf("k landed on the hidden row %q", r.Name)
		}
	}
	m.agents.PointAgentsAt("head:" + sc.a.ID)
	pressK(m, "/")
	for _, ch := range "core-agent" {
		pressK(m, string(ch))
	}
	pressK(m, "enter")
	if r, ok := m.agents.CursorRow(); ok && hidden(r) {
		t.Errorf("search landed on the hidden row %q", r.Name)
	}
}

// Enter on a folded parent's heading finds the agent that waits in a child,
// and opens the way to it.
func TestGroupEnterOnParentFindsAWaitingChild(t *testing.T) {
	sc := newGroupScene(t, 120, 30)
	m := sc.m
	m.agents.Inner().Folded[sc.a.ID] = true
	m.agents.PointAgentsAt("head:" + sc.a.ID)
	press(m, "enter")
	r, ok := m.agents.CursorRow()
	if !ok || r.Name != "fix-login" {
		t.Fatalf("Enter on the parent's heading went to %q, want fix-login in app (notice %q)", r.Name, m.notice)
	}
	if m.agents.Inner().Folded[sc.a.ID] {
		t.Error("the parent stayed folded over the agent the cursor went to")
	}
}

// c on a child's heading starts in the child, never in the parent.
func TestGroupCOnAChildsHeadingStartsInTheChild(t *testing.T) {
	sc := newGroupScene(t, 120, 30)
	m := sc.m
	m.agents.PointAgentsAt("head:" + sc.app.ID)
	pressC(m)
	if !m.agentPickerOpen() {
		t.Fatalf("c did not open the picker; notice %q", m.notice)
	}
	if p := m.agents.Inner().Picker; p == nil || p.Target.Dir != sc.app.Path {
		t.Errorf("c on app's heading starts in %+v, want %s", p.Target, sc.app.Path)
	}
}

// :brief on a child says which project it sits in; on a parent, how many sit
// inside it.
func TestGroupBriefSaysWhereTheProjectSits(t *testing.T) {
	sc := newGroupScene(t, 160, 45)
	m := sc.m
	if err := sc.ws.SetProjectLead(sc.a.ID, "manager"); err != nil {
		t.Fatal(err)
	}
	sc.poll(t)
	m.agents.PointAgentsAt("head:" + sc.app.ID)
	colon(m, "brief")
	wantAll(t, "child", sc.screen(), "inside parent, whose brief agents here are also told to read", "1 project inside it")
	press(m, "esc")
	m.agents.PointAgentsAt("head:" + sc.a.ID)
	colon(m, "brief")
	wantAll(t, "parent", sc.screen(), "2 projects inside it")
	if strings.Contains(sc.screen(), "inside parent") {
		t.Errorf("the parent's brief says it sits inside itself:\n%s", sc.screen())
	}
}
