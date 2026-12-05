package app

import (
	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// More tests for projects as the unit: starting into another project, terminal
// sessions, Arbor's own data folder, and the edges of adopting.

func TestAgentStartedIntoAnotherProjectShowsUnderItBeforeAnyPoll(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(working("a0000001", "alpha", e.a.Path))
	e.poll(t) // the poll learns every project's folder
	goView(e.m, common.ViewAgents)
	e.m.agents.Inner().Started["bee-new"] = agentsview.StartedAgent{At: time.Now(), ProjectID: e.b.ID}
	if got := headingBefore(e.m, "bee-new"); got != e.b.Name {
		t.Fatalf("the starting row is under %q, want %q", got, e.b.Name)
	}
	for _, r := range e.m.agents.AgentRows() {
		if r.Head && r.ProjectID == e.b.ID && r.Summary != "1 agent · working" {
			t.Errorf("heading = %q, want the starting row counted", r.Summary)
		}
	}
	// A project that is gone falls under Other.
	e.m.agents.Inner().Started["lost-new"] = agentsview.StartedAgent{At: time.Now(), ProjectID: "no-such-project"}
	e.m.agents.Inner().OtherOpen = true
	if got := headingBefore(e.m, "lost-new"); got != "Other" {
		t.Errorf("an unknown project's row is under %q, want Other", got)
	}
}

func TestTerminalSessionsDoNotSetAHeadingsState(t *testing.T) {
	e := newDeskEnv(t)
	e.listing(
		interactive("t0000001", "term", e.a.Path, 900, "blocked", "waiting"),
		working("a0000001", "alpha", e.a.Path),
	)
	e.poll(t)
	goView(e.m, common.ViewAgents)
	if got := e.m.agents.AgentRows()[0].Summary; got != "2 agents · working" {
		t.Errorf("heading = %q, want 2 agents · working", got)
	}
}

func TestAddRefusesArborsOwnDataFolder(t *testing.T) {
	e := newDeskEnv(t)
	sub := filepath.Join(e.ws.Home(), "projects")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{e.ws.Home(), sub} {
		command(e.m, "project add "+dir)
		if !strings.Contains(e.m.notice, "own data folder") {
			t.Errorf("%s: notice = %q", dir, e.m.notice)
		}
		if _, ok, _ := e.ws.FindProject(dir); ok {
			t.Errorf("%s was added", dir)
		}
	}
}

func TestAdoptRefusesARelativeFolder(t *testing.T) {
	e := newDeskEnv(t)
	otherAgent(t, e, "some/relative/dir")
	command(e.m, "adopt")
	if e.m.notice != "Arbor doesn't know which folder that agent works in" {
		t.Errorf("notice = %q", e.m.notice)
	}
}

func TestAdoptAWorkerWorktreeAddsTheRepo(t *testing.T) {
	e := newDeskEnv(t)
	repo := realDir(t)
	worktree := filepath.Join(repo, ".claude", "worktrees", "agent-x")
	if err := os.MkdirAll(worktree, 0o755); err != nil {
		t.Fatal(err)
	}
	otherAgent(t, e, worktree)
	command(e.m, "adopt")
	if _, ok, _ := e.ws.FindProject(repo); !ok {
		t.Errorf("the repo was not added; notice %q", e.m.notice)
	}
	all, _ := e.ws.ListProjects()
	for _, p := range all {
		if p.Path == worktree {
			t.Error("the worktree itself was added as a project")
		}
	}
}

func TestAdoptThroughASymlinkedFolder(t *testing.T) {
	e := newDeskEnv(t)
	target := realDir(t)
	link := filepath.Join(realDir(t), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	otherAgent(t, e, link)
	command(e.m, "adopt")
	if _, ok, _ := e.ws.FindProject(target); !ok {
		t.Errorf("the linked folder was not added; notice %q", e.m.notice)
	}
}

func TestCOnAnotherHeadingWorksWhileThePersonalProjectIsOpen(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	e.m.project = PersonalProject()
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	pressC(e.m)
	if !e.m.agentPickerOpen() {
		t.Fatalf("c on another project's heading with Personal open: notice %q", e.m.notice)
	}
	if opts, problem := e.m.agents.AgentOptions(e.m.agents.Inner().Picker.Choices[0], "n1"); problem != "" || opts.Dir != e.b.Path {
		t.Errorf("Dir = %q (problem %q), want %q", opts.Dir, problem, e.b.Path)
	}
	press(e.m, "esc")
	e.m.agents.Inner().CursorKey = "gone" // no row under the cursor: c refuses, naming the Projects page
	pressC(e.m)
	if e.m.agentPickerOpen() || !strings.Contains(e.m.notice, ":project") {
		t.Errorf("c with no row: picker %v notice %q", e.m.agentPickerOpen(), e.m.notice)
	}
}

// A project with no agents keeps its heading (every listed project shows);
// one taken off the list loses it, and the cursor on it is gone, not moved
// to another row.
func TestCursorOnAHeadingWhoseProjectGoesIsGoneNotMisdirected(t *testing.T) {
	e := newDeskEnv(t)
	twoProjects(t, e)
	e.m.agents.PointAgentsAt("head:" + e.b.ID)
	e.listing(working("a0000001", "alpha", e.a.Path))
	e.poll(t)
	if row, ok := e.m.agents.CursorRow(); !ok || row.Key != "head:"+e.b.ID {
		t.Fatalf("an emptied project lost its heading: %v", rowNames(e.m))
	}
	if err := e.ws.RemoveProject(e.b.ID); err != nil {
		t.Fatal(err)
	}
	e.poll(t)
	if _, ok := e.m.agents.CursorRow(); ok {
		t.Error("the cursor landed on another row after its heading vanished")
	}
	press(e.m, "enter")
	if !strings.Contains(e.m.notice, "gone") {
		t.Errorf("notice = %q", e.m.notice)
	}
}
