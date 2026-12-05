package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

// The flows of a worktree agent (pause, resume, fold, ship), the merge watch,
// :restart's skip, the inbox's p and the panes, with the agent's project not
// open: each runs and records in the agent's own project. The scene is the
// fold scene of project a (a parent and a child in their own worktrees),
// with project b opened afterwards through the switcher.

// foldElsewhere is the fold scene with project b open: its child is an agent
// of a project that is not open, under the cursor.
func foldElsewhere(t *testing.T, merged, withSession, tmux bool) *foldScene {
	t.Helper()
	s := newFoldScene(t, merged, withSession, tmux)
	ownProjectIs(t, s.m, s.b) // the window was started in b; the child is a's
	oneOnAt(s.m, 100, 40)
	s.m.showViewRaw(common.ViewAgents)
	s.m.agents.SetCursorKey("claude:cccc2222")
	if row, ok := s.m.agents.CursorRow(); !ok || row.ProjectID != s.a.ID {
		t.Fatalf("the cursor is not on a's child: %v", rowNames(s.m))
	}
	s.m.notice = ""
	return s
}

// stillOn checks that b is still the window's own project, no key logged a
// switch, and the cursor is still on the child's row.
func stillOn(t *testing.T, s *foldScene) {
	t.Helper()
	stillOnRow(t, s, "claude:cccc2222")
}

// stillOnRow is stillOn with the child's row key given: a paused child's
// listing (its process stopped, the list not polled since) gives way to its
// paused row, so w on a paused child starts from that row.
func stillOnRow(t *testing.T, s *foldScene, keys ...string) {
	t.Helper()
	if s.m.project.ID != s.b.ID {
		t.Errorf("project %q is open, want %q", s.m.project.Name, s.b.Name)
	}
	if n := len(logLines(t, s.ws, "Switched to project")); n != 0 {
		t.Errorf("%d switch lines in the log, want none", n)
	}
	if row, ok := s.m.agents.CursorRow(); !ok || !slices.Contains(keys, row.Key) {
		t.Errorf("the cursor left the child's row: %+v", row)
	}
}

// childOf is a's record of the child, as a's records hold it now.
func childOf(s *foldScene) *agentNodeView {
	n := s.m.stores[s.a.ID].tree.Get(s.child.ID)
	if n == nil {
		return nil
	}
	return &agentNodeView{paused: n.Paused, folded: n.EndedByYou}
}

type agentNodeView struct{ paused, folded bool }

// A working pane stays on screen after y (here a ship's), and a ":" typed at
// once opens the command line instead of going to the pane.
func TestAWorkingPaneStaysOnScreenAndColonOpensTheLine(t *testing.T) {
	s := newFoldScene(t, false, false, false)
	s.m.View()
	s.key("P")
	s.m.View()
	_, cmd := s.m.Update(keyMsg("y")) // the ship runs; its answer has not come back
	if cmd == nil || !s.m.tv.AgentFoldOpen() || s.m.tv.ConfirmOpen() {
		t.Fatalf("y did not start the ship: notice %q", s.m.notice)
	}
	if s.m.onePanelKind() != panelTree || !strings.Contains(screenOf(s.m), "Working") {
		t.Errorf("the working pane is not on screen:\n%s", screenOf(s.m))
	}
	press(s.m, ":")
	if !s.m.line.open() {
		t.Error("the \":\" right after y did not open the command line")
	}
	press(s.m, "esc")
	feed(s.m, cmd)
}

// A ":" typed right after the y of a pause, before the moment a just-drawn
// pane holds keys for has passed, opens the command line: the pausing pane
// has nothing to answer, so no key waits on it. (It was dropped: the pane's
// words changed with the y, and the new words held every key for a moment.)
func TestColonRightAfterThePausesYOpensTheLine(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	s.m.View()
	s.key("w")
	if !s.m.tv.ConfirmOpen() {
		t.Fatalf("w did not ask; notice %q", s.m.notice)
	}
	s.m.View()
	s.m.View() // the question has been on screen a while: y answers it
	frozen := s.m.oneNow()
	s.m.one.now = func() time.Time { return frozen } // from here no time passes between keys
	_, cmd := s.m.Update(keyMsg("y"))
	if !s.m.tv.AgentFoldOpen() || s.m.tv.ConfirmOpen() {
		t.Fatalf("y did not start the pause: notice %q", s.m.notice)
	}
	s.m.View() // Bubbletea draws the pausing pane after the y
	s.m.Update(keyMsg(":"))
	if !s.m.line.open() {
		t.Error("the \":\" right after the pause's y was dropped")
	}
	press(s.m, "esc")
	feed(s.m, cmd)
}

func TestWPausesAWorktreeAgentOfAnotherProjectThere(t *testing.T) {
	s := foldElsewhere(t, false, false, true)
	putFile(t, s.cwt+"/c.txt", "unsaved work\n") // the pause commits it, in a's worktree
	s.m.View()
	s.key("w")
	if !s.m.tv.AgentFoldOpen() || s.m.tv.FlowProject() != s.a.ID {
		t.Fatalf("w did not ask about a's child; notice %q", s.m.notice)
	}
	s.m.View()
	s.key("y")
	if s.m.tv.AgentFoldOpen() {
		t.Fatalf("the pause's answer was not taken in a: notice %q", s.m.notice)
	}
	if got := diffGit(t, s.cwt, "log", "-1", "--format=%s"); got != "arbor: pause" {
		t.Errorf("the child's branch tip is %q, want the pause commit in its worktree", got)
	}
	if !strings.Contains(s.m.notice, "child") || !strings.Contains(bottomLine(s.m), "child") {
		t.Errorf("the result does not name the child: %q", s.m.notice)
	}
	if strings.HasPrefix(s.m.notice, "Paused") && (childOf(s) == nil || !childOf(s).paused) {
		t.Errorf("paused, but a's record says otherwise: %+v", childOf(s))
	}
	stillOn(t, s)
}

func TestWResumesAWorktreeAgentOfAnotherProjectThere(t *testing.T) {
	s := foldElsewhere(t, false, false, true)
	n := s.m.stores[s.a.ID].tree.Get(s.child.ID)
	n.Paused, n.ResumeID = true, "sess-child"
	tracking.Stopped(n) // as w's pause notes it: the listing of the stopped process is the paused row's until a poll drops it
	s.m.View()
	_, cmd := s.m.Update(keyMsg("w"))
	if !s.m.tv.AgentFoldOpen() || s.m.tv.FlowProject() != s.a.ID {
		t.Fatalf("w did not start resuming a's child; notice %q", s.m.notice)
	}
	if s.m.onePanelKind() != panelTree || !strings.Contains(screenOf(s.m), "Resume child") {
		t.Errorf("the resume's pane is not on screen:\n%s", screenOf(s.m))
	}
	feed(s.m, cmd)
	if s.m.tv.AgentFoldOpen() {
		t.Fatalf("the resume's answer was not taken in a: notice %q", s.m.notice)
	}
	if !strings.Contains(s.m.notice, "child") {
		t.Errorf("the result does not name the child: %q", s.m.notice)
	}
	if strings.HasPrefix(s.m.notice, "Resumed") && n.Paused {
		t.Errorf("resumed, but a's record is still paused")
	}
	stillOnRow(t, s, "claude:cccc2222", agentsview.NodeRowKey(s.a.ID, s.child.ID))
}

func TestUFoldsAWorktreeAgentOfAnotherProjectThere(t *testing.T) {
	s := foldElsewhere(t, false, false, false)
	putFile(t, s.cwt+"/c.txt", "unsaved work\n")
	s.m.View()
	s.key("u")
	if !strings.HasPrefix(s.m.notice, "Fold child into parent? y/n") {
		t.Fatalf("u did not ask first: notice %q", s.m.notice)
	}
	s.m.View()
	s.key("y")
	if s.m.tv.AgentFoldOpen() {
		t.Fatalf("the fold's answers were not taken in a: notice %q", s.m.notice)
	}
	if got := diffGit(t, s.cwt, "log", "-1", "--format=%s"); !strings.HasPrefix(got, "arbor: fold") {
		t.Errorf("the child's branch tip is %q, want the fold's commit in a's worktree", got)
	}
	if !strings.HasPrefix(s.m.notice, "Not folded: child: ") && !strings.HasPrefix(s.m.notice, "Fold of child failed") {
		t.Errorf("the fold did not get as far as its summary, in a: %q", s.m.notice)
	}
	stillOn(t, s)
}

func TestPShipsAWorktreeAgentOfAnotherProjectThere(t *testing.T) {
	s := foldElsewhere(t, false, false, false)
	s.m.View()
	s.key("P")
	if !s.m.tv.AgentFoldOpen() || s.m.tv.FlowProject() != s.a.ID || !strings.Contains(screenOf(s.m), "pull request against main") {
		t.Fatalf("P did not get to its question in a: notice %q", s.m.notice)
	}
	s.m.View()
	s.key("y")
	if s.m.tv.AgentFoldOpen() {
		t.Fatalf("the ship's answer was not taken in a: notice %q", s.m.notice)
	}
	if len(logLines(t, s.ws, "· "+s.a.Name+" ·", "child", "ship stopped")) != 1 || len(logLines(t, s.ws, "· "+s.b.Name+" ·", "ship stopped")) != 0 {
		t.Errorf("the ship's line is not under a only; notice %q", s.m.notice)
	}
	stillOn(t, s)
}

// The merge watch looks at every project: a's child, whose parent merged it
// while b is open, is marked, and u finishes the fold instead of starting one.
func TestTheMergeWatchCoversAProjectThatIsNotOpen(t *testing.T) {
	s := foldElsewhere(t, false, false, false)
	n := s.m.stores[s.a.ID].tree.Get(s.child.ID)
	n.MergeAsked = "asked"
	diffGit(t, s.parent.WorktreePath, "merge", "-q", "--no-ff", "-m", "merge child", n.WorktreeBranch)
	pollAndLook(t, s.claudeEnv)
	if !n.MergedByParent {
		t.Fatalf("a's child was not seen as merged by its parent")
	}
	s.m.agents.SetCursorKey("claude:cccc2222")
	s.m.View()
	s.key("u")
	if !s.m.tv.AgentFoldOpen() || !strings.Contains(screenOf(s.m), "Finish the fold of") {
		t.Errorf("u did not open the finish pane: notice %q", s.m.notice)
	}
	s.key("esc")
}

// :restart skips an agent whose project another window took after the plan,
// with the reason, and the run ends instead of waiting for that lock.
func TestRestartSkipsAnAgentWhoseProjectIsTakenAfterThePlan(t *testing.T) {
	shortWaits(t)
	e := ownScene(t)
	closeReady(t, e)
	e.m.agents.SetCursorKey("claude:a0000001")
	colon(e.m, "restart")
	if !e.m.tv.AgentFoldOpen() {
		t.Fatalf("no :restart pane; notice %q", e.m.notice)
	}
	release := holdProject(t, e.projectEnv, e.b)
	defer release()
	runFlow(e.m, pressCmd(e.m, "y"))
	if e.m.tv.AgentFoldOpen() || !strings.Contains(e.m.notice, "Restarted 0 of 1") || !strings.Contains(e.m.notice, "beta-tmux (") ||
		!strings.Contains(e.m.notice, "Another Arbor window is changing") {
		t.Errorf("pane open %v, notice %q", e.m.tv.AgentFoldOpen(), e.m.notice)
	}
	if e.m.waitingChanges() != 0 {
		t.Errorf("%d results wait for b's lock", e.m.waitingChanges())
	}
}

// d on another project's agent that a restart stopped moves the cursor off
// that agent's row (its key is made from its own project).
func TestDMovesTheCursorOffTheDeletedRowOfAnotherProject(t *testing.T) {
	e := ownScene(t)
	cursorOnAgent(t, e, "bravo", e.b)
	key := e.m.agents.Inner().CursorKey
	press(e.m, "d")
	e.m.View()
	press(e.m, "y")
	if got := e.m.agents.Inner().CursorKey; got == key || got == "" {
		t.Errorf("the cursor key is %q after the delete, want a neighbour of %q", got, key)
	}
}

// The inbox's p stops an idle specialist in its own project when another one
// is open; while a :close is under way on that agent it refuses, in words.
func TestInboxPStopsASpecialistInItsOwnProject(t *testing.T) {
	e, clock := retireScene(t)
	m := e.m
	m.inboxStampActivity()
	clock.jump(4 * 24 * time.Hour)
	ownProjectIs(t, m, e.b)
	it, ok := retireFlag(m)
	if !ok || m.project.ID != e.b.ID {
		t.Fatalf("no flag with b open: %+v", m.inboxItems())
	}
	var in []string
	was := inboxStop
	inboxStop = func(m *Model, key string) tea.Cmd { in = append(in, m.keyStore().proj.ID); return was(m, key) }
	t.Cleanup(func() { inboxStop = was })
	m.closing = closeState{phase: closeWaiting, key: it.RowKey, name: "spec", projectID: e.a.ID}
	m.inbox.Point(it.ID)
	m.View()
	pressCmd(m, "p")
	if len(in) != 0 || !strings.Contains(m.notice, ":close of spec is under way on that agent") {
		t.Errorf("p while :close holds spec: stops %v, notice %q", in, m.notice)
	}
	m.closing = closeState{}
	m.inbox.Point(it.ID)
	m.View()
	pressCmd(m, "p")
	if len(in) != 1 || in[0] != e.a.ID {
		t.Fatalf("the stop ran in %v, want %s (notice %q)", in, e.a.Name, m.notice)
	}
	if m.project.ID != e.b.ID {
		t.Errorf("p opened %q", m.project.Name)
	}
}

// A flow's result stays on the bottom line until the next key, even when a
// later message cleared the notice; the next key ends it.
func TestAFlowsResultStaysOnTheBottomLineUntilTheNextKey(t *testing.T) {
	e := ownScene(t)
	asked := restoreWorld(t, e.m, map[string]string{"conv-bravo": bravoDir[e]})
	cursorOnAgent(t, e, "bravo", e.b)
	cmd := pressCmd(e.m, "w")
	e.m.agents.SetCursorKey("claude:a0000001") // the owner moved on (no key: the cursor set directly)
	runFlow(e.m, cmd)
	if len(*asked) != 1 {
		t.Fatalf("no restore: %q", e.m.notice)
	}
	e.m.notice = "" // a later message cleared it
	if b := bottomLine(e.m); !strings.Contains(b, "bravo") {
		t.Errorf("the result is gone from the bottom line: %q", b)
	}
	press(e.m, "j")
	if b := bottomLine(e.m); strings.Contains(b, "Restored bravo") {
		t.Errorf("the result outlived the next key: %q", b)
	}
}
