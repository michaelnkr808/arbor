package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Every listed project's agent records are kept, not only the open
// project's (stores.go): each poll writes and follows the records of every
// project, a restart's stopped agents are shown, counted and restored in
// every project, and each project is changed under its own lock. Made-up
// projects in temporary Arbor homes; no real tmux, Claude or ps runs.

// savedTree changes a project's saved tree on disk, the way an earlier run of
// Arbor (or another window) saved it.
func savedTree(t *testing.T, ws *workspace.Workspace, p workspace.Project, change func(*tree.Manager)) {
	t.Helper()
	tm, err := OpenTree(ws.SessionPath(p.ID))
	if err != nil {
		t.Fatal(err)
	}
	change(tm)
	if err := tree.Save(ws.SessionPath(p.ID), tm.State()); err != nil {
		t.Fatal(err)
	}
}

// recordedAgent adds the record of an agent Arbor started in tmux as process
// pid, in conversation conv, working in cwd.
func recordedAgent(tm *tree.Manager, name, conv, cwd string, pid int) *tree.Node {
	n, err := tm.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		panic(err)
	}
	n.ClaudeID, n.ClaudeName, n.Kept, n.AgentRuntime = "term-"+name, name, true, tree.RuntimeClaude
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = name, "%"+strconv.Itoa(pid), pid
	n.ResumeID, n.ClaudeCwd = conv, cwd
	return n
}

// restoreWorld gives m what a restore runs on: ps that says only Arbor itself
// runs (every recorded agent process is gone), each conversation's transcript
// in its folder (conv -> folder), and a tmux step that records what it was
// asked. tmux and claude must be "found" by the desk m has.
func restoreWorld(t *testing.T, m *Model, convs map[string]string) *[]tmuxdesk.StartOptions {
	t.Helper()
	m.userHome = t.TempDir()
	for conv, cwd := range convs {
		real, err := filepath.EvalSymlinks(cwd)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(m.userHome, ".claude", "projects", crew.Slug(real))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, conv+".jsonl"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m.agents.SetOutsideOps(t.TempDir(), func(pid int) (string, error) {
		if pid == os.Getpid() {
			return "Sat Nov 14 09:00:00 2026", nil
		}
		if start, err := psStandIn(pid); err == nil {
			return start, nil // a process the fake listing lists runs
		}
		return "", errors.New("not running")
	}, nil)
	var asked []tmuxdesk.StartOptions
	m.agents.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		asked = append(asked, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%9" + strconv.Itoa(len(asked)), PID: 9000 + len(asked)}, true, nil
	})
	return &asked
}

// shDesk makes tmux and claude "found" (any program on PATH) without a
// working tmux: the poll's tmux read fails, a restore's tmux step is
// restoreWorld's.
func shDesk(m *Model) {
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin = "sh", "sh"
	m.agents.EnableDesk(d)
}

// pollOn runs one poll of m's agents to the end and hands it to m.
func pollOn(t *testing.T, m *Model) {
	t.Helper()
	cmd := m.agents.PollNow()
	if cmd == nil {
		t.Fatal("no poll started")
	}
	m.Update(runCmdBounded(cmd))
}

// restartPolls runs as many polls as it takes to judge an agent that is no
// longer listed.
func restartPolls(t *testing.T, m *Model) {
	t.Helper()
	for i := 0; i < agentsview.MissesToRemove; i++ {
		pollOn(t, m)
	}
}

// rowNamed is the list's row of an agent by name (ok false when none).
func rowNamed(m *Model, name string) (agentsview.Row, bool) {
	for _, r := range m.agents.AgentRows() {
		if r.Name == name && !r.Head {
			return r, true
		}
	}
	return agentsview.Row{}, false
}

// logLines are today's daily-log lines that mention every one of words.
func logLines(t *testing.T, ws *workspace.Workspace, words ...string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(ws.Home(), "log", time.Now().Format(workspace.DayLayout)+".md"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		all := true
		for _, w := range words {
			all = all && strings.Contains(line, w)
		}
		if all {
			out = append(out, line)
		}
	}
	return out
}

// stoppedOnDisk says whether a project's saved tree holds the agent named
// name as stopped by a restart.
func stoppedOnDisk(t *testing.T, ws *workspace.Workspace, p workspace.Project, name string) bool {
	t.Helper()
	n := agentNamed(onDisk(t, ws, p), name)
	return n != nil && n.StoppedByRestart
}

// An agent Arbor started for a project that is not open (a later run, only
// the marks its start left) gets its record in that project's saved tree on
// the next poll, without the project being opened, and :close then finds it
// as Arbor's own agent.
func TestAnAgentOfAnotherProjectGetsItsRecordWithoutOpeningIt(t *testing.T) {
	e := newDeskEnv(t) // web open, nothing started this run
	web, api := e.a, e.b
	m := e.m
	e.inTmux(t, "arbor")
	t.Setenv("HOME", e.userHome)
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	m.leadSendFn = (&fakeSend{}).send

	const pid, start, sid = 7300, "Sat Nov 28 09:00:00 2026", "sess-rev"
	cards := t.TempDir()
	card := `{"pid":7300,"sessionId":"` + sid + `","cwd":"` + api.Path + `","procStart":"` + start +
		`","kind":"interactive","tmux":"api-reviewer:@1.%73","status":"idle"}`
	if err := os.WriteFile(filepath.Join(cards, "7300.json"), []byte(card), 0o600); err != nil {
		t.Fatal(err)
	}
	m.agents.SetOutsideOps(cards, func(p int) (string, error) {
		if p == pid {
			return start, nil
		}
		return "", os.ErrNotExist
	}, nil)
	prompt := m.ws.BriefPromptPath(api.ID, "api-reviewer")
	if err := os.MkdirAll(filepath.Dir(prompt), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prompt, []byte("You are a reviewer."), 0o600); err != nil {
		t.Fatal(err)
	}
	m.agents.SetLaunchReader(func(p int) ([]string, error) {
		if p != pid {
			return nil, os.ErrNotExist
		}
		return []string{"/usr/local/bin/claude", "--append-system-prompt-file", prompt, "--model", "opus"}, nil
	})
	real, err := filepath.EvalSymlinks(api.Path)
	if err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(e.userHome, ".claude", "projects", crew.Slug(real), sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.procs[pid] = 1
	e.setPanes("7300\tapi-reviewer\t%73\t" + api.Path + "\t" + api.ID)
	e.listing(fakeSession{ID: "ag000077", Name: "api-reviewer", Cwd: api.Path, State: "idle", Status: "idle", PID: pid, SessionID: sid})
	e.poll(t)

	if m.project.ID != web.ID {
		t.Fatalf("the poll opened %q", m.project.ID)
	}
	saved := agentNamed(onDisk(t, m.ws, api), "api-reviewer")
	if saved == nil || saved.Outside || !saved.Kept || saved.Process.TmuxPane != "%73" || saved.Process.TmuxPID != pid || saved.AgentModel != "opus" {
		t.Fatalf("api's saved tree has no record of the agent, with web open: %+v", saved)
	}
	if agentNamed(onDisk(t, m.ws, web), "api-reviewer") != nil {
		t.Error("the record went to the open project's tree")
	}
	selectAgent(t, m, "api-reviewer")
	if row, _ := m.agents.CursorRow(); row.Outside != nil || row.ProjectID != api.ID {
		t.Fatalf("the row: outside %+v, project %q", row.Outside, row.ProjectID)
	}
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf(":close did not take it for Arbor's own agent: %q", m.notice)
	}
	if n := m.stores[api.ID].tree.Get(m.closing.node); n == nil || n.ID != saved.ID || n.Process.TmuxPID != pid || m.project.ID != web.ID {
		t.Errorf(":close found %+v, want the record the poll saved (%s)", n, saved.ID)
	}
	press(m, "n")
}

// A restart ended the agents of two projects, the open one and another: both
// are marked on the next polls, each under its own project in the list and
// in the log, the bottom line counts both, one R restores both, each in its
// own folder under its own project's record, and each result is saved in its
// own project's session file.
func TestARestartInTwoProjectsIsMarkedCountedAndRestoredInEach(t *testing.T) {
	e := newClaudeEnv(t)
	m := e.m
	cwdA, cwdB := realDir(t), realDir(t)
	savedTree(t, e.ws, e.a, func(tm *tree.Manager) { recordedAgent(tm, "alpha", "conv-a", cwdA, 1001) })
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) { recordedAgent(tm, "beta", "conv-b", cwdB, 2002) })
	shDesk(m)
	asked := restoreWorld(t, m, map[string]string{"conv-a": cwdA, "conv-b": cwdB})
	restartPolls(t, m)

	for _, c := range []struct {
		p    workspace.Project
		name string
	}{{e.a, "alpha"}, {e.b, "beta"}} {
		if !stoppedOnDisk(t, e.ws, c.p, c.name) {
			t.Errorf("%s is not saved as stopped by a restart in %s", c.name, c.p.Name)
		}
		row, ok := rowNamed(m, c.name)
		if !ok || row.ProjectID != c.p.ID || row.State != agentsview.StoppedByRestartWords {
			t.Errorf("%s's row: %+v (found %v), want under %s", c.name, row, ok, c.p.Name)
		}
		if len(logLines(t, e.ws, "· "+c.p.Name+" ·", common.Quoted(c.name), "stopped by a restart")) != 1 {
			t.Errorf("no log line about %s under %s", c.name, c.p.Name)
		}
	}
	if note := m.agents.RestoreNote(); !strings.Contains(note, "2 agents stopped by a restart") {
		t.Errorf("bottom line note %q, want both counted", note)
	}

	screenOf(m)
	press(m, "R")
	screenOf(m)
	if !m.tv.RestorePending() || !strings.Contains(bottomLine(m), "Restore 2 agents? y/n") {
		t.Fatalf("R: pending %v, bottom line %q, notice %q", m.tv.RestorePending(), bottomLine(m), m.notice)
	}
	_, cmd := m.Update(keyMsg("y"))
	runRestoreCmds(m, cmd)
	if len(*asked) != 2 {
		t.Fatalf("the restores asked for %+v; notice %q", *asked, m.notice)
	}
	want := map[string][2]string{"conv-a": {cwdA, e.a.ID}, "conv-b": {cwdB, e.b.ID}}
	for _, o := range *asked {
		if w := want[o.Resume]; o.Dir != w[0] || o.ProjectID != w[1] {
			t.Errorf("restore of %s ran in %q for project %q, want %q for %q", o.Resume, o.Dir, o.ProjectID, w[0], w[1])
		}
	}
	for _, c := range []struct {
		p    workspace.Project
		name string
	}{{e.a, "alpha"}, {e.b, "beta"}} {
		n := agentNamed(onDisk(t, e.ws, c.p), c.name)
		if n == nil || n.StoppedByRestart || !strings.HasPrefix(n.Process.TmuxPane, "%9") {
			t.Errorf("%s's restore is not saved in %s: %+v", c.name, c.p.Name, n)
		}
		if len(logLines(t, e.ws, "· "+c.p.Name+" ·", common.Quoted(c.name), "restored")) == 0 {
			t.Errorf("no log line about %s's restore under %s", c.name, c.p.Name)
		}
	}
	if m.project.ID != e.a.ID {
		t.Errorf("R switched the open project to %q", m.project.ID)
	}
}

// w on the row of an agent a restart stopped in a project that is not open
// restores it, under that project's record.
func TestWOnAStoppedRowOfAnotherProjectRestoresIt(t *testing.T) {
	e := newClaudeEnv(t)
	m := e.m
	cwdB := realDir(t)
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) {
		recordedAgent(tm, "beta", "conv-b", cwdB, 2002).StoppedByRestart = true
	})
	shDesk(m)
	asked := restoreWorld(t, m, map[string]string{"conv-b": cwdB})
	pollOn(t, m)
	row, ok := rowNamed(m, "beta")
	if !ok || row.ProjectID != e.b.ID || row.State != agentsview.StoppedByRestartWords {
		t.Fatalf("no stopped row for beta under %s: %+v (found %v)", e.b.Name, row, ok)
	}
	m.agents.PointAgentsAt(row.Key)
	screenOf(m)
	_, cmd := m.Update(keyMsg("w"))
	runRestoreCmds(m, cmd)
	if len(*asked) != 1 || (*asked)[0].Dir != cwdB || (*asked)[0].ProjectID != e.b.ID {
		t.Fatalf("w asked for %+v; notice %q", *asked, m.notice)
	}
	if n := agentNamed(onDisk(t, e.ws, e.b), "beta"); n == nil || n.StoppedByRestart || n.Process.TmuxPane != "%91" {
		t.Errorf("beta's restore is not saved in %s: %+v", e.b.Name, n)
	}
}

// Node ids are positions and repeat across projects. Two projects each have
// two agents at the same positions: in the open one both were ended by a
// restart; in the other the first was too and the second is running. What is
// remembered by node id stays with its project: the running agent seen alive
// does not stop the open project's agent at its position from being marked,
// a restore running in the open project does not hide the other project's
// stopped agent at the same position from R, and each restore's result lands
// on its own project's agent.
func TestNodeIDsThatRepeatAcrossProjectsDoNotMixUp(t *testing.T) {
	e := newDeskEnv(t)
	m := e.m
	cwdA, cwdB := realDir(t), realDir(t)
	var alpha, a2, gamma, beta *tree.Node
	savedTree(t, e.ws, e.a, func(tm *tree.Manager) {
		alpha = recordedAgent(tm, "alpha", "conv-a", cwdA, 1001)
		a2 = recordedAgent(tm, "a2", "conv-a2", cwdA, 1002)
	})
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) {
		gamma = recordedAgent(tm, "gamma", "conv-g", cwdB, 2001)
		beta, _ = tm.AddAgentNode(tree.RootID, "beta", tree.NodeAgent, "")
		beta.ClaudeID, beta.ClaudeName, beta.Kept, beta.AgentRuntime = "bbbb0001", "beta", true, tree.RuntimeClaude
	})
	if alpha.ID != gamma.ID || a2.ID != beta.ID {
		t.Fatalf("the positions differ: %s/%s and %s/%s", alpha.ID, gamma.ID, a2.ID, beta.ID)
	}
	asked := restoreWorld(t, m, map[string]string{"conv-a": cwdA, "conv-a2": cwdA, "conv-g": cwdB})
	e.listing(working("bbbb0001", "beta", e.b.Path)) // beta runs; every recorded process is gone
	restartPolls(t, m)

	for _, c := range []struct {
		p    workspace.Project
		name string
	}{{e.a, "alpha"}, {e.a, "a2"}, {e.b, "gamma"}} {
		if !stoppedOnDisk(t, e.ws, c.p, c.name) {
			t.Errorf("%s is not saved as stopped by a restart in %s: %+v", c.name, c.p.Name, agentNamed(onDisk(t, e.ws, c.p), c.name))
		}
	}
	if n := onDisk(t, e.ws, e.b).Get(beta.ID); n == nil || n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Errorf("the running beta was judged: %+v", n)
	}

	// w on alpha starts its restore (its result not in yet) ...
	row, _ := rowNamed(m, "alpha")
	m.agents.PointAgentsAt(row.Key)
	screenOf(m)
	_, first := m.Update(keyMsg("w"))
	if first == nil {
		t.Fatalf("w did not restore alpha: %q", m.notice)
	}
	// ... and R still asks about gamma, at alpha's position in the other project.
	screenOf(m)
	press(m, "R")
	screenOf(m)
	if b := bottomLine(m); !m.tv.RestorePending() || !strings.Contains(b, "Restore 2 agents? y/n") || !strings.Contains(b, "gamma") || strings.Contains(b, "alpha") {
		t.Fatalf("R asked %q (pending %v), want a2 and gamma", b, m.tv.RestorePending())
	}
	_, rest := m.Update(keyMsg("y"))
	runRestoreCmds(m, rest)
	runRestoreCmds(m, first)
	if len(*asked) != 3 {
		t.Fatalf("restores asked for %d agents: %+v; notice %q", len(*asked), *asked, m.notice)
	}
	panes := map[string]string{}
	for i, o := range *asked {
		panes[o.Resume] = "%9" + strconv.Itoa(i+1)
	}
	for _, c := range []struct {
		p          workspace.Project
		name, conv string
	}{{e.a, "alpha", "conv-a"}, {e.a, "a2", "conv-a2"}, {e.b, "gamma", "conv-g"}} {
		n := agentNamed(onDisk(t, e.ws, c.p), c.name)
		if n == nil || n.StoppedByRestart || n.ResumeID != c.conv || n.Process.TmuxPane != panes[c.conv] {
			t.Errorf("%s in %s after the restores: %+v, want pane %s", c.name, c.p.Name, n, panes[c.conv])
		}
	}
	if n := onDisk(t, e.ws, e.b).Get(beta.ID); n == nil || n.Process.TmuxPane != "" || n.StoppedByRestart {
		t.Errorf("a restore's result landed on beta: %+v", n)
	}
}

// A project whose session file can't be read is left alone and says why when
// it is opened; the other projects' records are kept as before.
func TestAnUnreadableSessionFileLeavesTheOtherProjectsWorking(t *testing.T) {
	e := newClaudeEnv(t)
	c, err := e.ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	broken := e.ws.SessionPath(c.ID)
	if err := os.MkdirAll(filepath.Dir(broken), 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte("{this is not json")
	if err := os.WriteFile(broken, original, 0o600); err != nil {
		t.Fatal(err)
	}
	cwdB := realDir(t)
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) { recordedAgent(tm, "beta", "conv-b", cwdB, 2002) })
	m := openModel(t, e.ws, e.a, e.userHome) // a window started with c's file broken
	m.EnableClaude(e.client())
	m.agents.Inner().PollEvery = time.Millisecond
	shDesk(m)
	restoreWorld(t, m, map[string]string{"conv-b": cwdB})
	restartPolls(t, m)

	if !stoppedOnDisk(t, e.ws, e.b, "beta") {
		t.Error("the broken project stopped the others: beta is not marked")
	}
	if note := m.agents.RestoreNote(); !strings.Contains(note, "1 agent stopped by a restart") {
		t.Errorf("bottom line note %q", note)
	}
	if after, _ := os.ReadFile(broken); string(after) != string(original) {
		t.Errorf("the broken file was written: %q", after)
	}
	m.Shutdown()
	if after, _ := os.ReadFile(broken); string(after) != string(original) {
		t.Errorf("quitting wrote the broken file: %q", after)
	}
}

// One project held by another window is skipped while it is held; the other
// projects' records are kept meanwhile, and it catches up once it is free.
func TestAProjectHeldElsewhereLeavesTheOthersSyncing(t *testing.T) {
	shortWaits(t)
	e := newClaudeEnv(t)
	m := e.m
	c, err := e.ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	cwdB, cwdC := realDir(t), realDir(t)
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) { recordedAgent(tm, "beta", "conv-b", cwdB, 2002) })
	savedTree(t, e.ws, c, func(tm *tree.Manager) { recordedAgent(tm, "gamma", "conv-g", cwdC, 3003) })
	shDesk(m)
	restoreWorld(t, m, map[string]string{"conv-b": cwdB, "conv-g": cwdC})
	release := holdProject(t, e.projectEnv, c)
	held := fileBytes(t, e.projectEnv, c)
	restartPolls(t, m)
	if !stoppedOnDisk(t, e.ws, e.b, "beta") {
		t.Error("beta was not marked while another project was held elsewhere")
	}
	if fileBytes(t, e.projectEnv, c) != held {
		t.Error("the held project's file was written")
	}
	release()
	restartPolls(t, m)
	if !stoppedOnDisk(t, e.ws, c, "gamma") {
		t.Error("the held project did not catch up once it was free")
	}
}

// Two windows on one home both keep every project's records: each records
// the agent it started for a project neither has open, and the saved file
// keeps both (each change is made under the project's lock, after taking in
// what the other window saved).
func TestTwoWindowsBothKeepAnotherProjectsRecords(t *testing.T) {
	e := newDeskEnv(t)
	one := e.m
	two := secondWindow(t, e.projectEnv, e.a)
	two.EnableClaude(e.client())
	two.EnableDesk(e.desk)
	two.agents.Inner().PollEvery = time.Millisecond
	canStart(one)
	e.listing(working("alph0001", "alpha", e.b.Path), working("beta0001", "beta", e.b.Path))
	pollOn(t, one) // the agents get their panes and pids
	ws := map[string]*Model{"alpha": one, "beta": two}
	for name, m := range ws {
		row, ok := rowNamed(one, name)
		if !ok || row.Session == nil {
			t.Fatalf("no row for %s", name)
		}
		pid := row.Session.PID
		pane := one.agents.Inner().TmuxPanes[row.Session.ID] // the pane tmux gave it, as a start records it
		if pane == "" {
			pane = "%" + strconv.Itoa(pid)
		}
		m.agents.Inner().Started[name] = agentsview.StartedAgent{At: time.Now(), ProjectID: e.b.ID, Pane: pane, PID: pid,
			Program: tmuxdesk.ProgramClaude, Dir: e.b.Path}
	}
	for i := 0; i < 2; i++ {
		pollOn(t, one)
		pollOn(t, two)
	}
	disk := onDisk(t, e.ws, e.b)
	for name := range ws {
		if n := agentNamed(disk, name); n == nil || !n.Kept || n.Outside {
			t.Errorf("%s's record is not in %s's saved tree: %+v", name, e.b.Name, n)
		}
	}
	if agentNamed(onDisk(t, e.ws, e.a), "alpha") != nil || agentNamed(onDisk(t, e.ws, e.a), "beta") != nil {
		t.Error("a record went to the open project's tree")
	}
	free, err := workspace.Open(e.ws.Home()).LockProject(e.b.ID, 0)
	if err != nil {
		t.Fatalf("a window still holds %s: %v", e.b.Name, err)
	}
	free.Release()
}

// A worktree agent started for a project that is not open (c on its heading:
// "Start in: <project>"), here one beside the open project and one in a
// project nested inside it, gets one complete record in its own project's
// session file and none in the open project's, also after the polls; its
// "started" line is filed under its own project, and w can pause it.
func TestAWorktreeStartForAnotherProjectIsRecordedThereOnly(t *testing.T) {
	e := newDeskEnv(t)
	m := e.m
	canStart(m)
	subDir := filepath.Join(e.a.Path, "sub3")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sub, err := e.ws.AddProject(subDir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		p              workspace.Project
		name, wt, pane string
		pid            int
	}{
		{e.b, "q2", filepath.Join(e.ws.Home(), "worktrees", e.b.ID, "q2"), "%60010", 70001}, // the panes and pids the fake listing gives them, in order
		{sub, "q3", filepath.Join(e.ws.Home(), "worktrees", sub.ID, "q3"), "%60020", 70002},
	}
	for _, c := range cases {
		if err := os.MkdirAll(c.wt, 0o755); err != nil {
			t.Fatal(err)
		}
		// The identity a start reads (Identifier): the process's start, and
		// the tmux server (the fake tmux's is its first session, q2).
		m.Update(agentsview.AgentStartedMsg{Name: c.name, Runtime: tree.RuntimeClaude, ProjectID: c.p.ID,
			Wt: &agentsview.WorktreeMade{Path: c.wt, Branch: "arbor/" + c.name, Base: "main", Title: c.name, Pane: c.pane, PID: c.pid,
				Start: listedStart, Server: "q2"}})
		m.agents.Inner().Polling = false // the poll the start asks for is run below, with the listing
	}
	var listed []fakeSession
	for _, c := range cases {
		listed = append(listed, fakeSession{ID: c.name + "000001", Name: c.name, Cwd: c.wt, State: "done", Status: "idle", SessionID: "conv-" + c.name})
	}
	e.listing(listed...)
	for i := 0; i < agentsview.MissesToRemove+1; i++ {
		pollOn(t, m)
	}
	if m.project.ID != e.a.ID {
		t.Fatalf("the open project is %q", m.project.ID)
	}
	for _, c := range cases {
		var records []*tree.Node
		for _, n := range onDisk(t, e.ws, c.p).State().Nodes {
			if n.Type == tree.NodeAgent && n.Process.TmuxSession == c.name {
				records = append(records, n)
			}
		}
		if len(records) != 1 {
			t.Fatalf("%s has %d records in %s's file, want 1: %+v", c.name, len(records), c.p.Name, records)
		}
		if n := records[0]; n.WorktreePath != c.wt || n.WorktreeBranch != "arbor/"+c.name || n.BaseBranch != "main" || n.Process.TmuxPane != c.pane || n.Status == tree.StatusKilled {
			t.Errorf("%s's record in %s is not complete: %+v", c.name, c.p.Name, n)
		}
		// Written whole at the start (tracking.WriteProcess): the identity the
		// start read, saved with the record.
		if n := records[0]; n.Process.AgentPID != c.pid || n.Process.AgentStart != listedStart || n.Process.ProcServer != "q2" || n.Process.ProcAt == 0 {
			t.Errorf("%s's record lacks its identity: agent %d %q server %q at %d", c.name, n.Process.AgentPID, n.Process.AgentStart, n.Process.ProcServer, n.Process.ProcAt)
		}
		for _, n := range onDisk(t, e.ws, e.a).State().Nodes {
			if n.Process.TmuxSession == c.name || n.Title == c.name {
				t.Errorf("the open project's file holds %s: %+v", c.name, n)
			}
		}
		if len(logLines(t, e.ws, "· "+c.p.Name+" ·", common.Quoted(c.name), "started")) != 1 {
			t.Errorf("no started line for %s under %s", c.name, c.p.Name)
		}
		if len(logLines(t, e.ws, "· "+e.a.Name+" ·", common.Quoted(c.name))) != 0 {
			t.Errorf("a line about %s is filed under the open project", c.name)
		}
	}
	selectAgent(t, m, "q2")
	press(m, "w")
	if strings.Contains(m.notice, "Only an agent with its own worktree") || !m.tv.ConfirmOpen() {
		t.Errorf("w on q2: notice %q, pause question open %v", m.notice, m.tv.ConfirmOpen())
	}
}

// A record an older build filed in the open project for another project's
// worktree agent is the agent's one record: the polls neither end it (the
// agent is listed under its own project) nor make a second, partial record in
// that project.
func TestAMisfiledRecordIsNotEndedNorDoubled(t *testing.T) {
	e := newDeskEnv(t)
	m := e.m
	canStart(m)
	wt := filepath.Join(e.ws.Home(), "worktrees", e.b.ID, "q4")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	savedTree(t, e.ws, e.a, func(tm *tree.Manager) {
		n, _ := tm.AddAgentNode(tree.RootID, "q4", tree.NodeAgent, "tmux:q4")
		n.ClaudeID, n.Kept, n.AgentRuntime = "tmux:q4", true, tree.RuntimeClaude
		n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "q4", "%60010", 70001
		n.WorktreePath, n.WorktreeBranch, n.BaseBranch = wt, "arbor/q4", "main"
	})
	m.agents.Inner().Started["q4"] = agentsview.StartedAgent{At: time.Now(), ProjectID: e.b.ID, Pane: "%60010", PID: 70001,
		Program: tmuxdesk.ProgramClaude, Dir: wt}
	e.listing(fakeSession{ID: "q4000001", Name: "q4", Cwd: wt, State: "done", Status: "idle", SessionID: "conv-q4"})
	for i := 0; i < agentsview.MissesToRemove+1; i++ {
		pollOn(t, m)
	}
	// Once the rule binds it (it is the process this window's start of q4
	// names), the record moves whole to the project it was started for
	// (case "misfiled record" in agent-tracking.md, repairMisfiled): one record either way, never ended.
	inA, inB := agentNamed(onDisk(t, e.ws, e.a), "q4"), agentNamed(onDisk(t, e.ws, e.b), "q4")
	if inA != nil && inB != nil {
		t.Errorf("a second record was made: %+v and %+v", inA, inB)
	}
	n := inA
	if n == nil {
		n = inB
	}
	if n == nil || n.Status == tree.StatusKilled || n.WorktreePath != wt {
		t.Errorf("the misfiled record was ended or lost: %+v", n)
	}
}

// An agent Arbor started that sits on its startup question (the trust dialog
// or Code Mode) has no conversation to list yet: the polls that do not list it
// do not count against its record, so the record is not ended.
func TestAnAgentOnItsStartupQuestionIsNotCountedMissing(t *testing.T) {
	e := newClaudeEnv(t)
	m := e.m
	canStart(m)
	shDesk(m)
	n := addClaudeNode(t, m, "C1", "ag1", "idle")
	n.Process.TmuxSession = "ag1"
	m.persist()
	m.agents.Inner().Started["ag1"] = agentsview.StartedAgent{At: time.Now(), ProjectID: e.a.ID, Pane: "%7", PID: 4242, Program: tmuxdesk.ProgramClaude}
	m.Update(agentsview.TrustProbeMsg{Name: "ag1", Startup: true})
	for i := 0; i < agentsview.MissesToRemove+1; i++ {
		pollOn(t, m)
	}
	if got := m.tree.Get(n.ID); got == nil || got.Status == tree.StatusKilled {
		t.Errorf("the record of an agent on its startup question was ended: %+v", got)
	}
}

// inProject works on another project with only that project's lock: inside
// a message's handling it gives the open project's lock back first (one lock
// at a time) and takes it back afterwards.
func TestInProjectHoldsOneLockAndTakesTheOpenOneBack(t *testing.T) {
	e := newProjectEnv(t)
	m := e.m
	other := workspace.Open(e.ws.Home()) // another window
	if !m.lockOpen(projectLockWait) {    // as Update does for a message
		t.Fatal("no lock")
	}
	defer m.unlockOpen()
	m.budget = time.Now().Add(projectLockWait)
	ran := false
	why := m.inProject(e.b.ID, func(s *projectStore) {
		ran = true
		if free, err := other.LockProject(e.a.ID, 0); err != nil {
			t.Errorf("the open project's lock is held while %s is changed: %v", e.b.Name, err)
		} else {
			free.Release()
		}
		if _, err := other.LockProject(e.b.ID, 0); err == nil {
			t.Errorf("%s is changed without its lock", e.b.Name)
		}
	})
	if !ran || why != "" {
		t.Fatalf("inProject did not run: %q", why)
	}
	if m.hold.lock == nil || m.hold.id != e.a.ID || m.hold.elsewhere {
		t.Fatalf("the open project's lock was not taken back (held %v, elsewhere %v)", m.hold.lock != nil, m.hold.elsewhere)
	}
	if _, err := other.LockProject(e.a.ID, 0); err == nil {
		t.Error("another window could take the open project's lock after inProject")
	}
	if free, err := other.LockProject(e.b.ID, 0); err != nil {
		t.Errorf("%s is still locked after inProject: %v", e.b.Name, err)
	} else {
		free.Release()
	}
}

// R restores across projects while another window holds one of them: that
// project is refused with its reason, the others are restored.
func TestRRestoresTheProjectsThatAreFreeWhileOneIsHeld(t *testing.T) {
	shortWaits(t)
	e := newClaudeEnv(t)
	m := e.m
	c, err := e.ws.AddProject(realDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ws.RenameProject(c.ID, "held-one"); err != nil {
		t.Fatal(err)
	}
	c.Name = "held-one"
	cwdA, cwdB, cwdC := realDir(t), realDir(t), realDir(t)
	savedTree(t, e.ws, e.a, func(tm *tree.Manager) { recordedAgent(tm, "alpha", "conv-a", cwdA, 1001).StoppedByRestart = true })
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) { recordedAgent(tm, "beta", "conv-b", cwdB, 2002).StoppedByRestart = true })
	savedTree(t, e.ws, c, func(tm *tree.Manager) { recordedAgent(tm, "gamma", "conv-g", cwdC, 3003).StoppedByRestart = true })
	shDesk(m)
	asked := restoreWorld(t, m, map[string]string{"conv-a": cwdA, "conv-b": cwdB, "conv-g": cwdC})
	pollOn(t, m)
	screenOf(m)
	press(m, "R")
	screenOf(m)
	if !strings.Contains(bottomLine(m), "Restore 3 agents? y/n") {
		t.Fatalf("R asked %q; notice %q", bottomLine(m), m.notice)
	}
	release := holdProject(t, e.projectEnv, c)
	_, cmd := m.Update(keyMsg("y"))
	if !strings.Contains(m.notice, "window is changing held-one") {
		t.Errorf("notice %q does not say why held-one was not restored", m.notice)
	}
	runRestoreCmds(m, cmd)
	release()
	if !strings.Contains(m.notice, "Not restored") || !strings.Contains(m.notice, "gamma") || !strings.Contains(m.notice, "Restored") {
		t.Errorf("after the round the notice is %q, want it to say gamma was not restored", m.notice)
	}
	got := map[string]bool{}
	for _, o := range *asked {
		got[o.Resume] = true
	}
	if !got["conv-a"] || !got["conv-b"] || got["conv-g"] {
		t.Errorf("restored %v, want alpha and beta only", got)
	}
	if !stoppedOnDisk(t, e.ws, c, "gamma") || stoppedOnDisk(t, e.ws, e.b, "beta") || stoppedOnDisk(t, e.ws, e.a, "alpha") {
		t.Error("the files do not show alpha and beta restored and gamma still stopped")
	}
	if m.hold.lock != nil {
		t.Error("a lock is held after the message")
	}
}

// While the open project is held by another window, R and its y still work
// for the other projects (each under its own lock); the open project's
// stopped agents are refused with the reason.
func TestRWorksForTheOtherProjectsWhileTheOpenOneIsHeld(t *testing.T) {
	shortWaits(t)
	e := newClaudeEnv(t)
	m := e.m
	cwdA, cwdB := realDir(t), realDir(t)
	savedTree(t, e.ws, e.a, func(tm *tree.Manager) { recordedAgent(tm, "alpha", "conv-a", cwdA, 1001).StoppedByRestart = true })
	savedTree(t, e.ws, e.b, func(tm *tree.Manager) { recordedAgent(tm, "beta", "conv-b", cwdB, 2002).StoppedByRestart = true })
	shDesk(m)
	asked := restoreWorld(t, m, map[string]string{"conv-a": cwdA, "conv-b": cwdB})
	pollOn(t, m)
	release := holdProject(t, e.projectEnv, e.a)
	screenOf(m)
	press(m, "R")
	screenOf(m)
	if b := bottomLine(m); !strings.Contains(b, "Restore 1 agent? y/n (beta") || !strings.Contains(b, "not offered: alpha") {
		t.Fatalf("R asked %q, want beta offered and alpha not; notice %q", b, m.notice)
	}
	_, cmd := m.Update(keyMsg("y"))
	runRestoreCmds(m, cmd)
	release()
	if len(*asked) != 1 || (*asked)[0].Resume != "conv-b" {
		t.Errorf("restored %+v, want beta only", *asked)
	}
	if stoppedOnDisk(t, e.ws, e.b, "beta") || !stoppedOnDisk(t, e.ws, e.a, "alpha") {
		t.Error("the files do not show beta restored and alpha still stopped")
	}
}

// A restore's result for the open project that has to wait for its lock is
// recorded in that project even when another project is opened meanwhile.
func TestARestoreResultThatWaitsIsRecordedAfterASwitch(t *testing.T) {
	shortWaits(t)
	e := newClaudeEnv(t)
	m := e.m
	cwdA := realDir(t)
	savedTree(t, e.ws, e.a, func(tm *tree.Manager) { recordedAgent(tm, "alpha", "conv-a", cwdA, 1001).StoppedByRestart = true })
	shDesk(m)
	asked := restoreWorld(t, m, map[string]string{"conv-a": cwdA})
	pollOn(t, m)
	screenOf(m)
	press(m, "R")
	screenOf(m)
	_, cmd := m.Update(keyMsg("y"))
	release := holdProject(t, e.projectEnv, e.a) // another window holds the open project as the result comes
	runRestoreCmds(m, cmd)
	if len(*asked) != 1 || m.waitingChanges() != 1 {
		t.Fatalf("restores %d, waiting %d", len(*asked), m.waitingChanges())
	}
	// The window's own project changes inside a message while a is held
	// elsewhere (as removing a from the Projects page does): nothing of a's
	// could change meanwhile, so nothing is saved first.
	m.hold.elsewhere = true
	ownProjectIs(t, m, e.b)
	m.unlockOpen()
	m.hold.elsewhere = false
	release()
	m.Update(heldRetryMsg{})
	if n := agentNamed(onDisk(t, e.ws, e.a), "alpha"); n == nil || n.StoppedByRestart || n.Process.TmuxPane != "%91" {
		t.Errorf("the result was not recorded in %s after the switch: %+v (waiting %d)", e.a.Name, n, m.waitingChanges())
	}
}

// A :close is bound to its agent's project: its daily-log lines go under
// that project, not under the window's own.
func TestACloseLogsUnderItsAgentsProject(t *testing.T) {
	e := newProjectEnv(t)
	m := e.m
	m.closing = closeState{phase: closeWaiting, name: "q2", projectID: e.b.ID}
	_ = m.closeLog(&m.closing, "Close of \"q2\": typed /close")
	if len(logLines(t, e.ws, "· "+e.b.Name+" ·", "typed /close")) != 1 {
		t.Error("the close's line is not filed under the agent's project")
	}
}
