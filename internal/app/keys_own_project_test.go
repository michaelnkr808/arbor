package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A key or command on an agent of a project that is not open acts in that
// agent's own project (its store, its engine, its lock) and does not open it:
// the window's own project stays as it was, no "Switched to project" line is written, and the daily-log lines are
// filed under the agent's project. A flow's answers are recorded in its own
// project whatever the owner does meanwhile. Made-up projects in temporary
// Arbor homes; the fake tmux and claude only.

// bravoDir is the folder bravo (b's agent a restart stopped) worked in.
var bravoDir = map[*deskEnv]string{}

// ownScene has project a open and, in project b, an agent Arbor started in
// tmux (beta-tmux, pane %400, pid 500) and one a restart stopped (bravo),
// both recorded in b's session file only; the one screen lists both
// projects' agents.
func ownScene(t *testing.T) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	e.hostInTmux("beta-tmux", 400, 500)
	cwd := realDir(t)
	bravoDir[e] = cwd
	t.Cleanup(func() { delete(bravoDir, e) })
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) {
		n, err := tm.AddAgentNode(tree.RootID, "beta-tmux", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.ClaudeName, n.Kept, n.AgentRuntime = "bbbb0001", "beta-tmux", true, tree.RuntimeClaude
		n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.ClaudeCwd = "beta-tmux", "%400", 500, e.b.Path
		recordedAgent(tm, "bravo", "conv-bravo", cwd, 2002).StoppedByRestart = true
	})
	s := interactive("bbbb0001", "beta-tmux", e.b.Path, 500, "idle", "idle")
	s.SessionID = "sess-beta"
	e.listing(working("a0000001", "alpha", e.a.Path), s)
	e.poll(t) // reads b's file, saved after the model was made
	e.poll(t) // asks ps about the process b's record holds
	oneOnAt(e.m, 100, 40)
	e.m.showViewRaw(common.ViewAgents)
	e.m.notice = ""
	return e
}

// cursorOnAgent puts the cursor on an agent's row of project b.
func cursorOnAgent(t *testing.T, e *deskEnv, name string, p workspace.Project) {
	t.Helper()
	row, ok := rowNamed(e.m, name)
	if !ok || row.ProjectID != p.ID {
		t.Fatalf("no row of %s in %s: %v", name, p.Name, rowNames(e.m))
	}
	e.m.agents.SetCursorKey(row.Key)
	e.m.View()
}

// conversationNode is the agent node of a tree that records the conversation
// (or once recorded it: a deleted agent keeps its list id), nil when none.
func conversationNode(tm *tree.Manager, conv string) *tree.Node {
	for _, n := range tm.State().Nodes {
		if n.Type == tree.NodeAgent && (n.ResumeID == conv || n.ClaudeID == "term-"+strings.TrimPrefix(conv, "conv-")) {
			return n
		}
	}
	return nil
}

// stayedOpen checks that project a is still the window's own project, that
// nothing said or logged a switch, and that the lines with word are filed
// under b, not a.
func stayedOpen(t *testing.T, e *deskEnv, word string) {
	t.Helper()
	if e.m.project.ID != e.a.ID || e.m.projectStore.proj.ID != e.a.ID {
		t.Errorf("project %q is open now, want %q", e.m.project.Name, e.a.Name)
	}
	if strings.Contains(e.m.notice, "Switched") || len(logLines(t, e.ws, "Switched to project")) != 0 {
		t.Errorf("a switch was said or logged: notice %q", e.m.notice)
	}
	if word == "" {
		return
	}
	if len(logLines(t, e.ws, "· "+e.b.Name+" ·", word)) == 0 || len(logLines(t, e.ws, "· "+e.a.Name+" ·", word)) != 0 {
		t.Errorf("the %q line is not filed under %s only", word, e.b.Name)
	}
}

func TestDOnAnAgentOfAnotherProjectDeletesItThere(t *testing.T) {
	e := ownScene(t)
	cursorOnAgent(t, e, "bravo", e.b)
	press(e.m, "d")
	if !e.m.tv.StopPending() || e.m.tv.FlowProject() != e.b.ID {
		t.Fatalf("d did not ask about b's agent; notice %q", e.m.notice)
	}
	e.m.View()
	if b := bottomLine(e.m); !strings.Contains(b, "Delete bravo? y/n") {
		t.Errorf("bottom line %q", b)
	}
	press(e.m, "y")
	if n := conversationNode(onDisk(t, e.ws, e.b), "conv-bravo"); n == nil || !n.EndedByYou {
		t.Errorf("bravo in %s's file after the delete: %+v (notice %q)", e.b.Name, n, e.m.notice)
	}
	if n := conversationNode(onDisk(t, e.ws, e.a), "conv-bravo"); n != nil {
		t.Errorf("a record of bravo landed in %s: %+v", e.a.Name, n)
	}
	stayedOpen(t, e, "deleted")
}

// runFlow runs a command and what it leads to, handing every answer of a flow
// (one that names its project) to the model, as Bubbletea would; ticks and
// polls are left out.
func runFlow(m *Model, cmd tea.Cmd) {
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0 && steps < 100; steps++ {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := runCmdBounded(c)
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		if msgProject(msg) == "" {
			continue
		}
		_, next := m.Update(msg)
		queue = append(queue, next)
	}
}

// outsideInB adds to project b an agent Arbor did not start (out-agent,
// process 7300 in tmux pane %73), as the poll adopts it there, and returns
// a function that says whether the process still runs (SIGTERM ends it).
func outsideInB(t *testing.T, e *deskEnv) {
	t.Helper()
	const pid, start = 7300, "Sat Nov 28 09:00:00 2026"
	alive := true
	cards := t.TempDir()
	card := `{"pid":7300,"sessionId":"sess-out","cwd":"` + e.b.Path + `","procStart":"` + start +
		`","kind":"interactive","tmux":"out-agent:@1.%73","status":"idle"}`
	if err := os.WriteFile(filepath.Join(cards, "7300.json"), []byte(card), 0o600); err != nil {
		t.Fatal(err)
	}
	e.m.agents.SetOutsideOps(cards, func(p int) (string, error) {
		if p == pid {
			if alive {
				return start, nil
			}
			return "", os.ErrNotExist
		}
		return psStandIn(p) // the other listed processes run
	}, func(p int, _ syscall.Signal) error {
		if p == pid {
			alive = false
		}
		return nil
	})
	e.procs[pid] = 1
	e.setPanes("7300\tout-agent\t%73\t" + e.b.Path + "\t" + e.b.ID)
	s := interactive("bbbb0001", "beta-tmux", e.b.Path, 500, "idle", "idle")
	s.SessionID = "sess-beta"
	e.listing(working("a0000001", "alpha", e.a.Path), s,
		fakeSession{ID: "ag000077", Name: "out-agent", Cwd: e.b.Path, State: "idle", Status: "idle", PID: pid, SessionID: "sess-out"})
	e.poll(t)
	e.poll(t)
}

// outsideNode is b's record of out-agent (nil when none), read from the tree
// in memory. A stopped agent Arbor did not start has no list id until it runs
// again, so its node is written to a session file only once it is paused and
// kept.
func outsideNode(t *testing.T, e *deskEnv) *tree.Node {
	t.Helper()
	for _, n := range e.m.stores[e.b.ID].tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ResumeID == "sess-out" {
			return n
		}
	}
	return nil
}

// w on an agent of b that Arbor did not start stops it there (w's pause of
// such an agent): the question and its answer are b's, b's record of it says
// it is paused, and project a stays open.
func TestWPausesAnAgentOfAnotherProjectThere(t *testing.T) {
	e := ownScene(t)
	outsideInB(t, e)
	cursorOnAgent(t, e, "out-agent", e.b)
	press(e.m, "w")
	if !e.m.tv.StopPending() || e.m.tv.FlowProject() != e.b.ID {
		t.Fatalf("w did not ask about b's agent; notice %q", e.m.notice)
	}
	e.m.View() // the question is on screen before it is answered
	cmd := pressCmd(e.m, "y")
	runFlow(e.m, cmd)
	if n := outsideNode(t, e); n == nil || !n.Paused || n.Outside {
		t.Fatalf("out-agent in %s's records after the stop: %+v (notice %q)", e.b.Name, n, e.m.notice)
	}
	for _, n := range e.m.tree.State().Nodes {
		if n.Paused {
			t.Errorf("the stop was recorded in %s: %+v", e.a.Name, n)
		}
	}
	stayedOpen(t, e, "stopped (it was started outside Arbor)")
}

// w on an agent of b a restart stopped restores it there (w's resume): the
// restore runs in b's records and its result is saved in b's file.
func TestWResumesAnAgentOfAnotherProjectThere(t *testing.T) {
	e := ownScene(t)
	asked := restoreWorld(t, e.m, map[string]string{"conv-bravo": bravoDir[e]})
	cursorOnAgent(t, e, "bravo", e.b)
	runFlow(e.m, pressCmd(e.m, "w"))
	if len(*asked) != 1 || (*asked)[0].Resume != "conv-bravo" {
		t.Fatalf("restores %+v (notice %q)", *asked, e.m.notice)
	}
	if n := conversationNode(onDisk(t, e.ws, e.b), "conv-bravo"); n == nil || n.StoppedByRestart || n.Process.TmuxPane != "%91" {
		t.Errorf("bravo in %s's file after the restore: %+v", e.b.Name, n)
	}
	stayedOpen(t, e, "restored")
}

// b on an agent of b asks what the branch should do, for b: the branch would
// be made in b's folder and filed there.
func TestBOnAnAgentOfAnotherProjectBranchesThere(t *testing.T) {
	e := ownScene(t)
	e.inTmux(t, "arbor")
	cursorOnAgent(t, e, "beta-tmux", e.b)
	press(e.m, "b")
	if !e.m.agents.PromptOpen() || e.m.agents.BranchProject() != e.b.ID {
		t.Fatalf("b asked nothing for %s: open %v, project %q, notice %q", e.b.Name, e.m.agents.PromptOpen(), e.m.agents.BranchProject(), e.m.notice)
	}
	press(e.m, "esc")
	stayedOpen(t, e, "")
}

// beta-tmux of b can be closed and restarted by :close: transcript, no
// background command, a checked typing path.
func closeReady(t *testing.T, e *deskEnv) *fakeSend {
	t.Helper()
	t.Setenv("HOME", e.userHome) // where :restart's check looks for the saved conversation
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	real, err := filepath.EvalSymlinks(e.b.Path)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(e.userHome, ".claude", "projects", crew.Slug(real), "sess-beta.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	send := &fakeSend{}
	e.m.leadSendFn = send.send
	return send
}

// :close on an agent of b asks about it and runs in b, every step of it: the
// typing, the stop that ends the process (:restart's own checks, in b), and
// the new conversation's record, written to b's file only; project a stays
// open. The stop's tmux part and the start are stood in for (no real Claude).
func TestCloseOnAnAgentOfAnotherProjectRunsThere(t *testing.T) {
	e := ownScene(t)
	closeReady(t, e)
	wasStop, wasStart := closeStop, closeStart
	t.Cleanup(func() { closeStop, closeStart = wasStop, wasStart })
	stoppedIn := ""
	closeStop = func(m *Model, key string) tea.Cmd {
		cmd := wasStop(m, key) // :restart's checks and the node held as paused, in the project the keys work on
		if cmd == nil {
			return nil
		}
		s, node := m.keyStore(), m.closing.node
		stoppedIn = s.proj.ID
		return func() tea.Msg { // what a stop that worked leaves: the node stopped by a restart
			if n := s.tree.Get(node); n != nil {
				n.Paused, n.StoppedByRestart = false, true
			}
			return nil
		}
	}
	closeStart = func(*Model) func(context.Context, string, string, bool, string) (tmuxdesk.Started, error) {
		return func(_ context.Context, _, name string, _ bool, _ string) (tmuxdesk.Started, error) {
			return tmuxdesk.Started{Name: name, Pane: "%401", PID: 501}, nil
		}
	}
	cursorOnAgent(t, e, "beta-tmux", e.b)
	colon(e.m, "close")
	if e.m.closing.phase != closeConfirm || e.m.closing.projectID != e.b.ID {
		t.Fatalf("no question about b's agent: phase %v project %q notice %q", e.m.closing.phase, e.m.closing.projectID, e.m.notice)
	}
	node := e.m.closing.node
	if n := e.m.stores[e.b.ID].tree.Get(node); n == nil || n.Process.TmuxSession != "beta-tmux" {
		t.Fatalf("the close is about %+v, want b's beta-tmux", n)
	}
	e.m.View()
	for _, msg := range messages(pressCmd(e.m, "y")) { // "/close" typed through the checked path
		e.m.Update(msg)
	}
	if e.m.closing.phase != closeWaiting {
		t.Fatalf("after y: phase %v, notice %q", e.m.closing.phase, e.m.notice)
	}
	// /close is done: the summary's answer stops the agent and starts it again.
	_, cmd := e.m.Update(closeSummaryMsg{token: e.m.closing.token, project: e.b.ID, done: true})
	runFlow(e.m, cmd)
	if stoppedIn != e.b.ID {
		t.Fatalf("the stop ran in %q, want %s (notice %q)", stoppedIn, e.b.Name, e.m.notice)
	}
	if n := onDisk(t, e.ws, e.b).Get(node); n == nil || n.Process.TmuxPane != "%401" || n.Process.TmuxPID != 501 || n.StoppedByRestart || n.Paused {
		t.Errorf("b's file after the close: %+v (notice %q)", n, e.m.notice)
	}
	if n := e.m.tree.Get(node); n != nil && (n.Process.TmuxPane == "%401" || n.StoppedByRestart) {
		t.Errorf("the close's record landed in %s's tree: %+v", e.a.Name, n)
	}
	if e.m.closing.phase != closeNone || !strings.Contains(bottomLine(e.m), "Closed beta-tmux") {
		t.Errorf("phase %v, bottom line %q", e.m.closing.phase, bottomLine(e.m))
	}
	stayedOpen(t, e, "closed: started again")
}

// :restart plans b's agent in b and restarts it there: its step works on b's
// record and its log lines go under b.
func TestRestartRestartsAnAgentOfAnotherProjectThere(t *testing.T) {
	e := ownScene(t)
	closeReady(t, e)
	e.m.agents.SetCursorKey("claude:a0000001")
	colon(e.m, "restart")
	if !e.m.tv.AgentFoldOpen() || !strings.Contains(e.m.tv.AgentFoldView(), "beta-tmux") {
		t.Fatalf("no :restart pane with beta-tmux; notice %q", e.m.notice)
	}
	runFlow(e.m, pressCmd(e.m, "y"))
	if e.m.tv.AgentFoldOpen() || !strings.Contains(e.m.notice, "of 1 agents") {
		t.Errorf("the run did not end: notice %q", e.m.notice)
	}
	if len(logLines(t, e.ws, "· "+e.b.Name+" ·", "beta-tmux")) == 0 {
		t.Errorf("no line about beta-tmux under %s; notice %q", e.b.Name, e.m.notice)
	}
	stayedOpen(t, e, "")
}

// While a :close runs in b, w on an agent of a third project works there; w
// on the agent the close holds is refused in plain words.
func TestACloseInOneProjectLeavesKeysOnAnotherProjectFree(t *testing.T) {
	e := ownScene(t)
	c, err := e.ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	cwd := realDir(t)
	savedTree(t, e.ws, c, func(tm *tree.Manager) {
		recordedAgent(tm, "charlie", "conv-charlie", cwd, 3003).StoppedByRestart = true
	})
	asked := restoreWorld(t, e.m, map[string]string{"conv-charlie": cwd})
	e.poll(t)
	beta, ok := rowNamed(e.m, "beta-tmux")
	if !ok {
		t.Fatal("no beta-tmux row")
	}
	e.m.closing = closeState{phase: closeWaiting, key: beta.Key, name: "beta-tmux", projectID: e.b.ID}
	t.Cleanup(func() { e.m.closing = closeState{} })
	cursorOnAgent(t, e, "beta-tmux", e.b)
	press(e.m, "w")
	if !strings.Contains(e.m.notice, ":close of beta-tmux is under way on that agent") || e.m.tv.StopPending() || e.m.tv.AgentFoldOpen() {
		t.Errorf("w on the agent :close holds: notice %q", e.m.notice)
	}
	cursorOnAgent(t, e, "charlie", c)
	runFlow(e.m, pressCmd(e.m, "w"))
	if len(*asked) != 1 || (*asked)[0].Resume != "conv-charlie" {
		t.Fatalf("w on charlie restored %+v (notice %q)", *asked, e.m.notice)
	}
	if n := conversationNode(onDisk(t, e.ws, c), "conv-charlie"); n == nil || n.StoppedByRestart {
		t.Errorf("charlie in its file: %+v", n)
	}
	if e.m.project.ID != e.a.ID {
		t.Errorf("project %q is open", e.m.project.Name)
	}
}

// A flow's answer that comes after the owner moved the cursor to another
// project, and even opened another project with the switcher, is recorded
// in the flow's own project.
func TestAFlowsAnswerLandsInItsOwnProjectAfterTheOwnerMovesOn(t *testing.T) {
	e := ownScene(t)
	outsideInB(t, e)
	cursorOnAgent(t, e, "out-agent", e.b)
	press(e.m, "w")
	e.m.View()
	cmd := pressCmd(e.m, "y") // the stop runs; its answer has not come back
	e.m.agents.SetCursorKey("claude:a0000001")
	e.m.View()
	c, err := e.ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	ownProjectIs(t, e.m, c) // the window's own project changes under the running flow
	runFlow(e.m, cmd)
	if n := outsideNode(t, e); n == nil || !n.Paused || n.Outside {
		t.Errorf("out-agent in %s's file: %+v (notice %q)", e.b.Name, n, e.m.notice)
	}
	for _, p := range []workspace.Project{e.a, c} {
		for _, n := range onDisk(t, e.ws, p).State().Nodes {
			if n.Paused {
				t.Errorf("the answer touched %s: %+v", p.Name, n)
			}
		}
	}
}
