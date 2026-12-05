package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The open project's lock, held for one message at a time, and the reload of
// what another window saved (projectlock.go). Every test is two Arbor windows
// on one made-up home: two models, or a model and a bare lock taken the way
// another window takes it.

// shortWaits makes the lock's wait and the retry of a waiting result short,
// for the length of a test.
func shortWaits(t *testing.T) {
	t.Helper()
	wait, retry := projectLockWait, heldRetryAfter
	projectLockWait, heldRetryAfter = 60*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { projectLockWait, heldRetryAfter = wait, retry })
}

// longWait gives handling time to wait for a lock another window holds for a
// moment (otherWindowMeanwhile).
func longWait(t *testing.T) {
	t.Helper()
	wait := projectLockWait
	projectLockWait = 5 * time.Second
	t.Cleanup(func() { projectLockWait = wait })
}

// otherWindowMeanwhile is the other window in the middle of a change: it
// holds the project's lock now, and a moment later changes its tree, saves it
// and lets go. The returned function waits until it has.
func otherWindowMeanwhile(t *testing.T, e *projectEnv, p workspace.Project, other *Model, change func(*tree.Manager)) func() {
	t.Helper()
	release := holdProject(t, e, p)
	done := make(chan error, 1)
	go func() {
		time.Sleep(40 * time.Millisecond)
		change(other.tree)
		err := tree.Save(other.savePath, other.tree.State()) // under the lock this "window" holds
		release()
		done <- err
	}()
	return func() {
		t.Helper()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

// addKept adds a kept agent link named name to a tree, the way a start
// records one.
func addKept(tm *tree.Manager, name, id string) *tree.Node {
	n, err := tm.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		panic(err)
	}
	n.ClaudeID, n.ClaudeName, n.AgentRuntime, n.Kept, n.Process.TmuxSession = id, name, tree.RuntimeClaude, true, name
	return n
}

// secondWindow is another model on the same home and project as m.
func secondWindow(t *testing.T, e *projectEnv, p workspace.Project) *Model {
	t.Helper()
	m := openModel(t, e.ws, p, e.userHome)
	send(m, tea.WindowSizeMsg{Width: 140, Height: 30})
	canStart(m)
	return m
}

// canStart readies a model's record of the agents it started, as turning
// claude on does.
func canStart(m *Model) {
	if m.agents.Inner().Started == nil {
		m.agents.Inner().Started = map[string]agentsview.StartedAgent{}
	}
}

// started is the message a start in a worktree ends with: its node is made and
// saved (agentsview addWorktreeNode), a change to the tree through Update.
func started(p workspace.Project, name string) agentsview.AgentStartedMsg {
	return agentsview.AgentStartedMsg{Name: name, Runtime: tree.RuntimeClaude, ProjectID: p.ID,
		Wt: &agentsview.WorktreeMade{Path: "/made/up/" + name, Branch: "arbor/" + name, Title: name}}
}

// agentNamed is the node of the tmux session name in a tree, nil when none.
func agentNamed(t *tree.Manager, name string) *tree.Node {
	for _, n := range t.State().Nodes {
		if n.Type == tree.NodeAgent && n.Process.TmuxSession == name {
			return n
		}
	}
	return nil
}

// onDisk is the project's saved tree as the file holds it now.
func onDisk(t *testing.T, ws *workspace.Workspace, p workspace.Project) *tree.Manager {
	t.Helper()
	m, err := OpenTree(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Two windows each make a change in turn, and then many at once: every
// change is on disk and in both windows afterwards. Without the reload the
// second window's save drops the first one's change; without the lock the
// changes made at once overwrite each other.
func TestTwoWindowsKeepEachOthersChanges(t *testing.T) {
	e := newProjectEnv(t)
	one, two := e.m, secondWindow(t, e, e.a)
	canStart(one)

	one.Update(started(e.a, "alpha"))
	two.Update(started(e.a, "beta"))
	press(one, "j") // any message that takes the lock takes the file in
	for _, name := range []string{"alpha", "beta"} {
		if agentNamed(onDisk(t, e.ws, e.a), name) == nil {
			t.Errorf("%s is not on disk", name)
		}
		for i, m := range []*Model{one, two} {
			if agentNamed(m.tree, name) == nil {
				t.Errorf("window %d does not have %s", i+1, name)
			}
		}
	}

	// At once: each window starts five agents while the other does too.
	var wg sync.WaitGroup
	for i, m := range []*Model{one, two} {
		wg.Add(1)
		go func(m *Model, prefix string) {
			defer wg.Done()
			for n := 0; n < 5; n++ {
				m.Update(started(e.a, prefix+string(rune('0'+n))))
			}
		}(m, []string{"one-", "two-"}[i])
	}
	wg.Wait()
	press(one, "j")
	press(two, "j")
	disk := onDisk(t, e.ws, e.a)
	for _, prefix := range []string{"one-", "two-"} {
		for n := 0; n < 5; n++ {
			name := prefix + string(rune('0'+n))
			if agentNamed(disk, name) == nil || agentNamed(one.tree, name) == nil || agentNamed(two.tree, name) == nil {
				t.Errorf("%s was lost (disk %v, one %v, two %v)", name, agentNamed(disk, name) != nil,
					agentNamed(one.tree, name) != nil, agentNamed(two.tree, name) != nil)
			}
		}
	}
}

// A change the other window saved is what this window's next handler starts
// from: R finds nothing to restore once the other window restored the agent.
func TestOtherWindowsSaveIsSeenBeforeTheNextHandlerActs(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	n, asked := stoppedAgent(t, m)
	m.persist()
	two := secondWindow(t, sc.projectEnv, sc.a)
	if theirs := two.tree.Get(n.ID); theirs == nil || !theirs.StoppedByRestart {
		t.Fatalf("the other window does not have the stopped agent: %+v", theirs)
	}
	screenOf(m)
	longWait(t)
	// The other window restores it while R is pressed here: R waits for the
	// lock, and then starts from what the other window saved.
	done := otherWindowMeanwhile(t, sc.projectEnv, sc.a, two, func(tm *tree.Manager) { tm.Get(n.ID).StoppedByRestart = false })
	press(m, "R")
	done()
	if m.tv.RestorePending() || len(*asked) > 0 {
		t.Fatalf("R offered an agent the other window restored (notice %q)", m.notice)
	}
	if n := m.tree.Get(n.ID); n == nil || n.StoppedByRestart {
		t.Errorf("this window's node did not take the other window's change: %+v", n)
	}
}

// stoppedAgent puts an agent a restart stopped into m's tree, with the
// stand-ins a restore runs on (see TestOneScreenRAsksOnceAndYOnlyCountsOnceTheQuestionWasDrawn),
// and returns its node and the starts the restore asked for.
func stoppedAgent(t *testing.T, m *Model) (*tree.Node, *[]tmuxdesk.StartOptions) {
	t.Helper()
	n, err := m.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime = "term-a", true, tree.RuntimeClaude
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "bright-moss", "%1", 100
	n.ResumeID, n.ClaudeCwd, n.StoppedByRestart = "conv-a", t.TempDir(), true
	return n, restoreStandIns(t, m, n.ClaudeCwd)
}

// restoreStandIns are the stand-ins a restore runs on in m, for an agent that
// worked in cwd on conversation conv-a; it returns the starts asked for.
func restoreStandIns(t *testing.T, m *Model, cwd string) *[]tmuxdesk.StartOptions {
	t.Helper()
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin = "sh", "sh"
	m.agents.EnableDesk(d)
	m.userHome = t.TempDir()
	real, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		t.Fatal(err)
	}
	transcripts := filepath.Join(m.userHome, ".claude", "projects", crew.Slug(real))
	if err := os.MkdirAll(transcripts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(transcripts, "conv-a.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == os.Getpid() {
			return "Sat Nov 14 09:00:00 2026", nil
		}
		return "", errors.New("not running")
	}, nil)
	var asked []tmuxdesk.StartOptions
	m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		asked = append(asked, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%9", PID: 9}, true, nil
	})
	return &asked
}

// holdProject takes the project's lock the way another window does, until
// the returned function gives it back.
func holdProject(t *testing.T, e *projectEnv, p workspace.Project) func() {
	t.Helper()
	lock, err := workspace.Open(e.ws.Home()).LockProject(p.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lock.Release)
	return lock.Release
}

// fileBytes is the session file as it is now ("" when there is none).
func fileBytes(t *testing.T, e *projectEnv, p workspace.Project) string {
	t.Helper()
	data, err := os.ReadFile(e.ws.SessionPath(p.ID))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(data)
}

// While another window holds the project's lock, handling waits for it, then
// takes the "held elsewhere" path: the y of a restore question starts no
// restore in the held project and writes nothing there, and says why (R is
// answered per project, each under its own lock). A restore's result that comes
// while the lock is held is not handled (its record would be left unsaved): it
// waits, and is recorded once the lock is free.
func TestHeldLockWaitsThenDoesNothingAndAResultWaitsForIt(t *testing.T) {
	shortWaits(t)
	sc := oneScene(t, 120, 30)
	m := sc.m
	n, asked := stoppedAgent(t, m)
	m.persist()
	screenOf(m)
	press(m, "R")
	screenOf(m)
	if !m.tv.RestorePending() {
		t.Fatalf("R did not ask; notice %q", m.notice)
	}

	two := secondWindow(t, sc.projectEnv, sc.a)
	release := holdProject(t, sc.projectEnv, sc.a)
	addKept(two.tree, "beta", "tmux:beta") // the window that holds the lock saves a change
	if err := tree.Save(two.savePath, two.tree.State()); err != nil {
		t.Fatal(err)
	}
	before := fileBytes(t, sc.projectEnv, sc.a)
	began := time.Now()
	_, cmd := m.Update(keyMsg("y"))
	if waited := time.Since(began); waited < projectLockWait {
		t.Errorf("the key was handled after %v, without waiting for the lock", waited)
	}
	runRestoreCmds(m, cmd)
	if len(*asked) > 0 {
		t.Fatalf("the restore started while the project was held elsewhere: %+v", *asked)
	}
	if !strings.Contains(m.notice, "Not restored") || !strings.Contains(m.notice, "window is changing "+sc.a.Name) {
		t.Errorf("notice = %q", m.notice)
	}
	if fileBytes(t, sc.projectEnv, sc.a) != before {
		t.Error("the session file was written while another window held the lock")
	}

	// Free again: R and y restore. Its result comes while the lock is held again.
	release()
	screenOf(m)
	press(m, "R")
	screenOf(m)
	_, cmd = m.Update(keyMsg("y"))
	var results []tea.Msg
	for _, msg := range messages(cmd) {
		if _, tick := msg.(agentsview.ClaudeTickMsg); !tick {
			results = append(results, msg)
		}
	}
	if len(*asked) != 1 {
		t.Fatalf("y did not restore: %+v (notice %q)", *asked, m.notice)
	}
	release = holdProject(t, sc.projectEnv, sc.a)
	before = fileBytes(t, sc.projectEnv, sc.a)
	var waiting []tea.Cmd
	for _, msg := range results {
		_, c := m.Update(msg)
		waiting = append(waiting, c)
	}
	if !n.StoppedByRestart || fileBytes(t, sc.projectEnv, sc.a) != before {
		t.Fatal("the restore's result was handled while another window held the lock")
	}
	if note := m.heldNote(); !strings.Contains(note, "wait to be recorded") {
		t.Errorf("status = %q, want it to say a change waits", note)
	}
	release()
	for _, c := range waiting {
		runRestoreCmds(m, c)
	}
	disk := onDisk(t, sc.ws, sc.a)
	if saved := disk.Get(n.ID); saved == nil || saved.StoppedByRestart || saved.Process.TmuxPane != "%9" {
		t.Errorf("the restore was not recorded once the lock was free: %+v", saved)
	}
	if agentNamed(disk, "beta") == nil {
		t.Error("the restore's save dropped what the other window saved while it held the lock")
	}
}

// The quit save goes through the lock: refused while another window holds
// it (nothing written), and with it free it keeps what the other window saved.
func TestQuitSaveGoesThroughTheLock(t *testing.T) {
	shortWaits(t)
	e := newProjectEnv(t)
	one, two := e.m, secondWindow(t, e, e.a)
	canStart(one)
	one.Update(started(e.a, "alpha"))

	release := holdProject(t, e, e.a)
	before := fileBytes(t, e, e.a)
	one.Shutdown()
	if err := one.SaveErr(); err == nil || !strings.Contains(err.Error(), "Another Arbor window is changing") {
		t.Errorf("quit save error = %v", err)
	}
	if fileBytes(t, e, e.a) != before {
		t.Error("the quit save wrote while another window held the lock")
	}
	release()

	two.Update(started(e.a, "beta"))
	one.Shutdown()
	if err := one.SaveErr(); err != nil {
		t.Fatal(err)
	}
	disk := onDisk(t, e.ws, e.a)
	if agentNamed(disk, "alpha") == nil || agentNamed(disk, "beta") == nil {
		t.Error("the quit save dropped the other window's change")
	}
}

// The cursor stays on its agent across a reload, even when the agent's node
// has another id now: this window's mirror of an agent it found (never saved)
// gives way to the node the other window saved for the same agent, and its id
// now names another agent.
func TestCursorStaysOnTheSameAgentAcrossAReload(t *testing.T) {
	e := newProjectEnv(t)
	one := e.m
	canStart(one)
	one.Update(started(e.a, "alpha"))
	two := secondWindow(t, e, e.a)

	mirror, err := one.tree.AddAgentNode(tree.RootID, "found", tree.NodeAgent, "claude:abc")
	if err != nil {
		t.Fatal(err)
	}
	mirror.ClaudeID, mirror.ClaudeName, mirror.AgentRuntime, mirror.ClaudeState = "abc", "found", tree.RuntimeClaude, "working"
	one.cursorID = mirror.ID

	// The other window starts beta (it takes the mirror's id) and keeps the
	// found agent as its own node, while j is pressed here.
	longWait(t)
	var beta, kept *tree.Node
	done := otherWindowMeanwhile(t, e, e.a, two, func(tm *tree.Manager) {
		beta = addKept(tm, "beta", "tmux:beta")
		kept = addKept(tm, "found", "abc")
		kept.Process.TmuxSession = ""
	})
	press(one, "j") // takes the file in; j itself moves the Agents list, not the tree cursor
	done()
	if beta.ID != mirror.ID {
		t.Fatalf("the scene needs beta on the mirror's id %s, got %s", mirror.ID, beta.ID)
	}
	n := one.tree.Get(one.cursorID)
	if n == nil || n.ClaudeID != "abc" || n.ID != kept.ID {
		t.Fatalf("cursor on %+v, want the found agent's saved node %s", n, kept.ID)
	}
	if n.ClaudeState != "working" {
		t.Errorf("the state the poll saw was lost in the reload: %q", n.ClaudeState)
	}
	alpha := agentNamed(one.tree, "alpha")
	if alpha == nil || one.tree.Get(alpha.ID) != alpha {
		t.Error("alpha lost its node")
	}
}

// A restore spans several messages; the other window saves a change between
// them. The restore still finishes, on the same node, and both changes are on
// disk.
func TestRestoreFinishesWhenTheTreeWasReloadedBetweenItsMessages(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	n, asked := stoppedAgent(t, m)
	m.persist()
	two := secondWindow(t, sc.projectEnv, sc.a)
	screenOf(m)
	press(m, "R")
	screenOf(m)
	_, cmd := m.Update(keyMsg("y"))
	if cmd == nil {
		t.Fatalf("y started nothing; notice %q", m.notice)
	}

	// The other window starts beta between the y and the restore's result,
	// while the result waits for the lock.
	longWait(t)
	done := otherWindowMeanwhile(t, sc.projectEnv, sc.a, two, func(tm *tree.Manager) { addKept(tm, "beta", "tmux:beta") })
	runRestoreCmds(m, cmd)
	done()
	if len(*asked) != 1 {
		t.Fatalf("the restore asked for %+v", *asked)
	}
	if got := m.tree.Get(n.ID); got != n || n.StoppedByRestart || n.Process.TmuxPane != "%9" {
		t.Errorf("the restore did not finish on its node: %+v", m.tree.Get(n.ID))
	}
	disk := onDisk(t, sc.ws, sc.a)
	if agentNamed(disk, "beta") == nil {
		t.Error("the restore's save dropped the other window's change")
	}
	if saved := disk.Get(n.ID); saved == nil || saved.StoppedByRestart || saved.Process.TmuxPane != "%9" {
		t.Errorf("the restore is not on disk: %+v", saved)
	}
}

// A line about what the poll saw is written by one window only, while two
// have the project open; the other takes over once the first leaves.
func TestPollLinesAreWrittenOnce(t *testing.T) {
	e := newProjectEnv(t)
	one, two := e.m, secondWindow(t, e, e.a)
	canStart(one)
	count := func() int {
		data, _ := os.ReadFile(filepath.Join(e.ws.Home(), "log", time.Now().Format(workspace.DayLayout)+".md"))
		return strings.Count(string(data), "seen-line")
	}
	one.logSeen("seen-line 1")
	two.logSeen("seen-line 1")
	if got := count(); got != 1 {
		t.Fatalf("the line was written %d times, want once", got)
	}
	one.Shutdown()
	two.logSeen("seen-line 2")
	if got := count(); got != 2 {
		t.Errorf("after the first window quit the line count is %d, want 2", got)
	}
}

// Regression: a tmux restart stopped an agent, R's question is open in
// both windows, and y is pressed in both. The first y claims the agent's
// conversation and restores it; the second starts nothing and says why, both
// while the first restore runs and after it is recorded.
func TestRestoreQuestionOpenInTwoWindowsRestoresOnce(t *testing.T) {
	sc := oneScene(t, 120, 30)
	one := sc.m
	n, askedOne := stoppedAgent(t, one)
	one.persist()
	two := secondWindow(t, sc.projectEnv, sc.a)
	two.showViewRaw(one.view)
	autoClock(two) // a question takes its answer once it has been on screen a moment
	askedTwo := restoreStandIns(t, two, n.ClaudeCwd)
	two.agents.Inner().Polled = true // the list has worked: R may ask (as in one)
	for _, m := range []*Model{one, two} {
		screenOf(m)
		press(m, "R")
		screenOf(m)
		if !m.tv.RestorePending() {
			t.Fatalf("R did not ask; notice %q", m.notice)
		}
	}
	_, cmd := one.Update(keyMsg("y")) // the first restore runs (its result not in yet)
	_, cmdTwo := two.Update(keyMsg("y"))
	said := two.notice
	if two.tv.RestorePending() {
		t.Fatal("the second window's y did not reach the question")
	}
	runRestoreCmds(two, cmdTwo)
	if len(*askedTwo) > 0 {
		t.Fatalf("the second window restored the agent the first is restoring: %+v", *askedTwo)
	}
	if !strings.HasPrefix(said, "Restored in the other Arbor window: ") || strings.Contains(said, "Not restored") { // a plain note
		t.Errorf("second window's notice = %q", said)
	}
	runRestoreCmds(one, cmd)
	if len(*askedOne) != 1 {
		t.Fatalf("the first window's restore asked for %+v (notice %q)", *askedOne, one.notice)
	}
	// Asked again in the second window after the first one recorded it: there
	// is nothing to restore.
	press(two, "R")
	screenOf(two)
	if two.tv.RestorePending() {
		press(two, "y")
	}
	if len(*askedTwo) > 0 {
		t.Fatalf("the second window restored it after it was recorded: %+v", *askedTwo)
	}
	disk := onDisk(t, sc.ws, sc.a)
	count := 0
	for _, d := range disk.State().Nodes {
		if d.Type == tree.NodeAgent && d.ResumeID == "conv-a" {
			count++
		}
	}
	if saved := disk.Get(n.ID); count != 1 || saved == nil || saved.StoppedByRestart || saved.Process.TmuxPane != "%9" {
		t.Errorf("on disk: %d nodes for the conversation, record %+v", count, saved)
	}
}

// A restore's result comes after another window deleted the agent and started
// a new one that took its id: nothing is written onto the new agent.
func TestRestoreResultDoesNotLandOnAReusedID(t *testing.T) {
	sc := oneScene(t, 120, 30)
	m := sc.m
	n, asked := stoppedAgent(t, m)
	m.persist()
	two := secondWindow(t, sc.projectEnv, sc.a)
	screenOf(m)
	press(m, "R")
	screenOf(m)
	_, cmd := m.Update(keyMsg("y"))
	longWait(t)
	var other *tree.Node
	done := otherWindowMeanwhile(t, sc.projectEnv, sc.a, two, func(tm *tree.Manager) {
		if err := tm.RemoveNode(n.ID); err != nil {
			panic(err)
		}
		for other == nil || other.ID < n.ID && len(tm.Root().ChildrenIDs) < 20 {
			other = addKept(tm, "other-agent", "other-id") // ids fill up again until one takes the old id
			if other.ID != n.ID {
				other.Process.TmuxSession, other.ClaudeID = "filler-"+other.ID, "filler-"+other.ID
			}
		}
		other.Process.TmuxPane, other.Process.TmuxPID = "%5", 55
	})
	runRestoreCmds(m, cmd)
	done()
	if other.ID != n.ID {
		t.Fatalf("the scene needs the new agent on the old id %s, got %s", n.ID, other.ID)
	}
	if len(*asked) != 1 {
		t.Fatalf("the restore asked for %+v", *asked)
	}
	got := onDisk(t, sc.ws, sc.a).Get(n.ID)
	if got == nil || got.Process.TmuxSession != "other-agent" || got.Process.TmuxPane != "%5" || got.Process.TmuxPID != 55 || got.ClaudeID != "other-id" {
		t.Errorf("the restore was written onto the agent that took the id: %+v", got)
	}
	if mine := m.tree.Get(n.ID); mine == nil || mine.Process.TmuxPane != "%5" {
		t.Errorf("this window's node of the new agent: %+v", mine)
	}
	if !strings.Contains(m.notice, "recorded nothing") {
		t.Errorf("notice = %q", m.notice)
	}
}

// A node the other window removed stays removed here, and this window's next
// save does not bring it back.
func TestOtherWindowsRemovalStaysRemoved(t *testing.T) {
	e := newProjectEnv(t)
	one := e.m
	canStart(one)
	one.Update(started(e.a, "alpha"))
	two := secondWindow(t, e, e.a)
	alpha := agentNamed(two.tree, "alpha")
	if alpha == nil {
		t.Fatal("the other window does not have alpha")
	}
	if err := two.tree.RemoveNode(alpha.ID); err != nil {
		t.Fatal(err)
	}
	two.persist()
	one.Update(started(e.a, "beta")) // a change and a save in this window
	if agentNamed(one.tree, "alpha") != nil {
		t.Error("alpha is back in this window")
	}
	disk := onDisk(t, e.ws, e.a)
	if agentNamed(disk, "alpha") != nil || agentNamed(disk, "beta") == nil {
		t.Errorf("on disk: alpha %v (want gone), beta %v", agentNamed(disk, "alpha") != nil, agentNamed(disk, "beta") != nil)
	}
}

// A removal another window makes between this window's reading of the file
// (at startup, or at a switch) and its first look under the lock stays a
// removal.
func TestRemovalBeforeTheFirstLookStaysRemoved(t *testing.T) {
	e := newProjectEnv(t)
	canStart(e.m)
	e.m.Update(started(e.a, "alpha"))
	loaded, err := OpenTree(e.ws.SessionPath(e.a.ID)) // the new window reads the file
	if err != nil {
		t.Fatal(err)
	}
	gone := agentNamed(e.m.tree, "alpha")
	if err := e.m.tree.RemoveNode(gone.ID); err != nil { // and the first one removes alpha meanwhile
		t.Fatal(err)
	}
	e.m.persist()
	m := New(loaded, e.ws.SessionPath(e.a.ID), Home{Workspace: e.ws, Project: e.a, UserHome: e.userHome}, quietSettings(), filepath.Join(e.ws.Home(), "settings.json"))
	t.Cleanup(m.releaseLogRole)
	canStart(m)
	m.Update(started(e.a, "beta"))
	if agentNamed(m.tree, "alpha") != nil || agentNamed(onDisk(t, e.ws, e.a), "alpha") != nil {
		t.Error("the new window brought back alpha, which the other window removed")
	}
}

// Results that waited for the lock are handled in the order they came, and
// before a newer message.
func TestWaitingResultsKeepTheirOrder(t *testing.T) {
	shortWaits(t)
	e := newProjectEnv(t)
	m := e.m
	canStart(m)
	release := holdProject(t, e, e.a)
	m.Update(started(e.a, "alpha"))
	m.Update(started(e.a, "beta"))
	if m.waitingChanges() != 2 || agentNamed(m.tree, "alpha") != nil {
		t.Fatalf("waiting %d, alpha made %v", m.waitingChanges(), agentNamed(m.tree, "alpha") != nil)
	}
	release()
	m.Update(started(e.a, "gamma"))
	a, b, c := agentNamed(m.tree, "alpha"), agentNamed(m.tree, "beta"), agentNamed(m.tree, "gamma")
	if a == nil || b == nil || c == nil {
		t.Fatalf("missing: alpha %v beta %v gamma %v", a != nil, b != nil, c != nil)
	}
	if !(a.ID < b.ID && b.ID < c.ID) {
		t.Errorf("handled out of order: alpha %s, beta %s, gamma %s", a.ID, b.ID, c.ID)
	}
	if m.heldNote() != "" {
		t.Errorf("note still says %q", m.heldNote())
	}
}

// While another window keeps the project (an older Arbor), only the first key
// waits the whole time; the next ones try briefly and are refused at once.
func TestKeysDoNotStallWhileTheProjectStaysHeld(t *testing.T) {
	wait := projectLockWait
	projectLockWait = 300 * time.Millisecond
	t.Cleanup(func() { projectLockWait = wait })
	e := newProjectEnv(t)
	holdProject(t, e, e.a)
	began := time.Now()
	press(e.m, "d")
	if waited := time.Since(began); waited < projectLockWait {
		t.Fatalf("the first key waited only %v", waited)
	}
	began = time.Now()
	press(e.m, "d")
	if waited := time.Since(began); waited > projectLockWait/2 {
		t.Errorf("the second key waited %v", waited)
	}
	if !strings.Contains(e.m.notice, "d did nothing") {
		t.Errorf("notice = %q", e.m.notice)
	}
}

// Quitting records the results that still wait when the lock is free by
// then, and says plainly what it could not record when it is not.
func TestQuitRecordsWaitingResultsOrSaysWhatIsLeft(t *testing.T) {
	shortWaits(t)
	q := quitLockWait
	quitLockWait = 100 * time.Millisecond
	t.Cleanup(func() { quitLockWait = q })
	e := newProjectEnv(t)
	m := e.m
	canStart(m)
	release := holdProject(t, e, e.a)
	m.Update(started(e.a, "alpha"))
	m.Shutdown()
	if err := m.SaveErr(); err == nil || !strings.Contains(err.Error(), "1 change Arbor made could not be recorded") {
		t.Errorf("quit error = %v", err)
	}
	release()
	m.Shutdown()
	if err := m.SaveErr(); err != nil {
		t.Fatal(err)
	}
	if agentNamed(onDisk(t, e.ws, e.a), "alpha") == nil {
		t.Error("the waiting start was not recorded on quit")
	}
}
