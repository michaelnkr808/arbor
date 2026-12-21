package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// withoutClaudeList makes Claude Code's list unreadable the way how says:
// "missing" (no claude on PATH) or "failing" (claude is there and its list
// fails on every poll).
func withoutClaudeList(t *testing.T, e *deskEnv, how string) {
	t.Helper()
	switch how {
	case "missing":
		otherProgramOnPath(t)
		t.Cleanup(hideClaude(t, e.bin))
	case "failing":
		e.set("agents.fail", "1000000")
	default:
		t.Fatalf("unknown way %q", how)
	}
}

var claudeListWays = []string{"missing", "failing"}

// codexStartedWithoutClaude starts a Codex agent in a worktree of its own
// while Claude Code's list can't be read, as the c picker does, and polls.
func codexStartedWithoutClaude(t *testing.T, how string) (e *deskEnv, name, wt string) {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	e = newDeskEnv(t)
	withoutClaudeList(t, e, how)
	m := e.m
	canStart(m)
	name = "wt-cx"
	wt = filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: tree.RuntimeCodex, Program: tmuxdesk.ProgramCodex, ProjectID: e.a.ID,
		Model: "gpt-x", Effort: "high", Skip: true,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 71000, Start: listedStart, Server: name}})
	m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(codexPaneLineIn(name, "%1", wt))
	setCapture(t, idleScreen)
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	return e, name, wt
}

func TestACodexAgentLearnsItsConversationWithoutClaudesList(t *testing.T) {
	for _, how := range claudeListWays {
		t.Run(how, func(t *testing.T) {
			e, name, wt := codexStartedWithoutClaude(t, how)
			n := agentNamed(onDisk(t, e.ws, e.a), name)
			if n == nil || !n.Kept || n.Status == tree.StatusKilled || n.WorktreePath != wt || n.AgentRuntime != tree.RuntimeCodex {
				t.Fatalf("the record: %+v", n)
			}
			id := codexThreadIn(t, wt)
			e.poll(t)
			if n = agentNamed(onDisk(t, e.ws, e.a), name); n.ResumeID != id {
				t.Errorf("conversation %q, want %q", n.ResumeID, id)
			}
			if how == "failing" && e.m.agents.Inner().PollErr == "" {
				t.Error("the failed list left no note")
			}
		})
	}
}

func TestACodexAgentInThePlainProjectFolderGetsARecordWithoutClaudesList(t *testing.T) {
	for _, how := range claudeListWays {
		t.Run(how, func(t *testing.T) {
			t.Setenv("CODEX_HOME", t.TempDir())
			e := newDeskEnv(t)
			withoutClaudeList(t, e, how)
			m := e.m
			canStart(m)
			name := "cx-folder"
			m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: tree.RuntimeCodex, Program: tmuxdesk.ProgramCodex, ProjectID: e.a.ID,
				Dir: e.a.Path, Pane: "%1", PID: 71000, Start: listedStart, Model: "gpt-x", Effort: "high"})
			m.agents.Inner().Polling = false
			e.setSessions(name)
			e.setPanes(codexPaneLineIn(name, "%1", e.a.Path))
			setCapture(t, idleScreen)
			for i := 0; i < 3; i++ {
				e.poll(t)
			}
			n := agentNamed(onDisk(t, e.ws, e.a), name)
			if n == nil || !n.Kept || n.Status == tree.StatusKilled || n.Process.TmuxPane != "%1" || n.ClaudeCwd != e.a.Path || n.AgentModel != "gpt-x" || n.AgentEffort != "high" {
				t.Fatalf("the record: %+v", n)
			}
			selectAgent(t, m, name)
			colon(m, "close")
			if strings.Contains(m.notice, "no record") {
				t.Errorf(":close: %q", m.notice)
			}
		})
	}
}

// newCodexCloseWithout is newCodexCloseEnv's agent, started while Claude
// Code's list can't be read.
func newCodexCloseWithout(t *testing.T, how string) *codexCloseEnv {
	t.Helper()
	e, name, wt := codexStartedWithoutClaude(t, how)
	c := &codexCloseEnv{deskEnv: e, name: name, wt: wt, send: &fakeSend{}}
	c.id = codexThreadIn(t, wt)
	matches, _ := filepath.Glob(filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "*", "*", "*", "rollout-*"+c.id+".jsonl"))
	if len(matches) != 1 {
		t.Fatalf("the conversation's file: %v", matches)
	}
	c.file = matches[0]
	e.poll(t)
	if n := c.node(t); n.ResumeID != c.id {
		t.Fatalf("the record: %+v", n)
	}
	m := e.m
	m.leadSendFn = c.send.send
	c.realBackground = agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil })
	t.Cleanup(c.realBackground)
	t.Cleanup(func() { m.keeper().shutdown() })
	closeAuto = false
	t.Cleanup(func() { closeAuto = true })
	wasStop, wasStart, wasTimer := closeStop, closeStartCodex, closeTimer
	closeStop = func(m *Model, key string) tea.Cmd {
		c.stops++
		if cmd := wasStop(m, key); cmd == nil {
			return nil
		}
		node := m.closing.node
		return func() tea.Msg {
			if n := m.keyStore().tree.Get(node); n != nil {
				n.Paused, n.StoppedByRestart = false, true
			}
			return nil
		}
	}
	var err error
	if c.report, c.reportKey, err = workspace.NewTurnReport(); err != nil {
		t.Fatal(err)
	}
	c.fresh = agentsview.CodexFresh{Started: tmuxdesk.Started{Name: name, Pane: codexNewPane, PID: codexNewPID}, Report: tmuxdesk.Report{Name: c.report, Own: true}}
	closeStartCodex = func(*Model) func(context.Context, string, string, bool, string, string) (agentsview.CodexFresh, error) {
		return func(_ context.Context, dir, name string, skip bool, old, greeting string) (agentsview.CodexFresh, error) {
			c.starts = append(c.starts, dir+" "+name+" "+old)
			if err := c.m.ws.OpenTurnReport(c.fresh.Report.Name, c.reportKey); err != nil {
				t.Error(err)
			}
			return c.fresh, nil
		}
	}
	closeTimer = func(_ time.Duration, msg tea.Msg) tea.Cmd { c.timers = append(c.timers, msg); return nil }
	t.Cleanup(func() { closeStop, closeStartCodex, closeTimer = wasStop, wasStart, wasTimer })
	return c
}

func TestCloseACodexAgentWithoutClaudesList(t *testing.T) {
	for _, how := range claudeListWays {
		t.Run(how, func(t *testing.T) {
			c := newCodexCloseWithout(t, how)
			c.closesThrough(t)
			n := c.node(t)
			if c.stops != 1 || len(c.starts) != 1 || c.starts[0] != c.wt+" "+c.name+" " {
				t.Fatalf("stops %d starts %v", c.stops, c.starts)
			}
			if n.ResumeID != "" || len(n.PrevResumeIDs) != 1 || n.PrevResumeIDs[0] != c.id || n.ReportAs != c.report {
				t.Errorf("conversations: now %q, earlier %v, report %q", n.ResumeID, n.PrevResumeIDs, n.ReportAs)
			}
			if c.m.notice != "Closed "+c.name+": it starts again as a new conversation" {
				t.Errorf("notice %q", c.m.notice)
			}
			c.show(t, idleScreen)
			c.newThread(t, codexNewThread)
			if err := c.m.ws.SaveTurnReport(c.report, c.reportKey, codexNewThread, time.Now()); err != nil {
				t.Fatal(err)
			}
			c.show(t, idleScreen)
			if n := c.node(t); n.ResumeID != codexNewThread || !n.ResumeReported {
				t.Errorf("the new conversation %q reported %v", n.ResumeID, n.ResumeReported)
			}
		})
	}
}

func TestAFailingClaudeListJudgesNoClaudeRecord(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("alpha", 1000, 1001)
	e.hostInTmux("bravo", 2000, 2001)
	for name, pid := range map[string]int{"alpha": 1000, "bravo": 2000} {
		recordedAgent(e.m.tree, name, "conv-"+name, e.a.Path, pid).Process.AgentPID = pid + 1
	}
	e.listing(interactive("conv-alpha", "alpha", e.a.Path, 1001, "working", "busy"), interactive("conv-bravo", "bravo", e.a.Path, 2001, "done", "idle"))
	for i := 0; i < 3; i++ {
		settle(e.m, e.poll(t))
	}
	before := claudeRows(e.m)
	records := map[string]tree.Node{}
	for _, name := range []string{"alpha", "bravo"} {
		n := agentNamed(e.m.tree, name)
		if n == nil || n.Status == tree.StatusKilled {
			t.Fatalf("no record of %s: %+v", name, n)
		}
		records[name] = *n
	}
	var heard []string
	e.m.agents.AddListener(func(evs []common.AgentEvent) {
		for _, ev := range evs {
			heard = append(heard, ev.Name)
		}
	})
	e.set("agents.fail", "1000000")
	e.listing()
	e.setSessions()
	e.setPanes()
	for i := 0; i < agentsview.MissesToRemove+3; i++ {
		settle(e.m, e.poll(t))
	}
	if e.m.agents.Inner().PollErr == "" {
		t.Error("the failed list left no note")
	}
	if got := claudeRows(e.m); len(got) != len(before) {
		t.Errorf("rows %+v, were %+v", got, before)
	} else {
		for k, r := range before {
			if got[k] != r {
				t.Errorf("row %s is %+v, was %+v", k, got[k], r)
			}
		}
	}
	for name, was := range records {
		n := agentNamed(e.m.tree, name)
		if n == nil || n.Status != was.Status || n.StoppedByRestart || n.EndedByYou || n.ClaudeID != was.ClaudeID {
			t.Errorf("record %s was judged: %+v", name, n)
		}
	}
	if recs := todaysRecords(t, e); len(recs) != 0 {
		t.Errorf("history %+v", recs)
	}
	if len(heard) != 0 {
		t.Errorf("events %v", heard)
	}
}

func TestAClaudeListThatFailsFromTheStartJudgesNoClaudeRecord(t *testing.T) {
	e := newDeskEnv(t)
	e.hostInTmux("alpha", 1000, 1001)
	running := recordedAgent(e.m.tree, "alpha", "conv-alpha", e.a.Path, 1000)
	running.Process.AgentPID = 1001
	e.set("agents.fail", "1000000")
	for i := 0; i < agentsview.MissesToRemove+5; i++ {
		e.poll(t)
	}
	if got := e.m.tree.Get(running.ID); got == nil || got.Status == tree.StatusKilled || got.StoppedByRestart || got.EndedByYou {
		t.Errorf("record was judged: %+v", got)
	}
	if recs := todaysRecords(t, e); len(recs) != 0 {
		t.Errorf("history %+v", recs)
	}
	var heard []string
	e.m.agents.AddListener(func(evs []common.AgentEvent) {
		for _, ev := range evs {
			heard = append(heard, ev.Name)
		}
	})
	e.set("agents.fail", "0")
	e.listing(interactive("conv-alpha", "alpha", e.a.Path, 1001, "working", "busy"))
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	if got := e.m.tree.Get(running.ID); got == nil || got.Status == tree.StatusKilled || got.StoppedByRestart {
		t.Errorf("the running record did not carry on: %+v", got)
	}
	if n := agentRowCount(e.m, "alpha"); n != 1 {
		t.Errorf("alpha has %d rows: %v", n, rowNames(e.m))
	}
	if len(heard) != 0 {
		t.Errorf("the first list that worked rang for %v", heard)
	}
}

// polled polls with this screen in the agent's pane and runs what the poll
// gave back, the close's own steps included: nothing calls closeAfterPoll.
func (c *codexCloseEnv) polled(t *testing.T, screen string) {
	t.Helper()
	setCapture(t, screen)
	for _, r := range c.m.closeRuns() {
		r.busy = false
	}
	closeStep(c.m, c.poll(t))
}

func TestACodexCloseMovesOnWithPollsWhoseClaudeListFails(t *testing.T) {
	c := newCodexCloseWithout(t, "failing")
	c.ask(t)
	closeAuto = true
	c.says(t, "user", closeWrapUpCodex(false, ""))
	c.polled(t, workingScreen)
	c.says(t, "assistant", "Memory: NOTES.md\nGit: abc1234 Wrap up\nOpen loops: none")
	c.polled(t, finishedScreen)
	c.polled(t, finishedScreen)
	if c.stops != 1 || len(c.starts) != 1 {
		t.Fatalf("stops %d starts %v phase %v notice %q", c.stops, c.starts, c.m.closing.phase, c.m.notice)
	}
	if c.m.notice != "Closed "+c.name+": it starts again as a new conversation" {
		t.Errorf("notice %q", c.m.notice)
	}
}

func TestABareRestartWhileClaudesListFailsLeavesOutAStoppedCodexRecord(t *testing.T) {
	e, name, _ := codexStartedWithoutClaude(t, "failing")
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	codexThreadIn(t, filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name))
	e.poll(t)
	stoppedRecord(t, e.m, "gone-cx", tree.RuntimeCodex)
	e.poll(t)
	command(e.m, "restart")
	if !strings.HasPrefix(e.m.notice, "Restart 1 idle agent? y/n") || !strings.Contains(e.m.notice, name) || strings.Contains(e.m.notice, "gone-cx") {
		t.Errorf("restart: %q", e.m.notice)
	}
}

// A :close asked about an agent of a project that is not the open one reads
// its conversation in that project again at y, not in the open one.
func TestCloseACodexAgentOfAProjectThatIsNotOpen(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	e := newDeskEnv(t)
	m := e.m
	canStart(m)
	name := "cx-other"
	m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: tree.RuntimeCodex, Program: tmuxdesk.ProgramCodex, ProjectID: e.b.ID,
		Dir: e.b.Path, Pane: "%1", PID: 71000, Start: listedStart, Model: "gpt-x", Effort: "high"})
	m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(codexPaneLineIn(name, "%1", e.b.Path))
	setCapture(t, idleScreen)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	n := agentNamed(m.stores[e.b.ID].tree, name)
	if n == nil {
		t.Fatal("no record")
	}
	report, key, err := workspace.NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ws.OpenTurnReport(report, key); err != nil {
		t.Fatal(err)
	}
	n.ReportAs, n.ReportOwn = report, true
	day := filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "2026", "12", "01")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"` + codexNewThread + `","cwd":"` + e.b.Path + `","originator":"codex-tui","source":"cli","timestamp":"2026-12-01T11:00:00.000Z"}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-12-01T11-00-00-"+codexNewThread+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.ws.SaveTurnReport(report, key, codexNewThread, time.Now()); err != nil {
		t.Fatal(err)
	}
	e.poll(t)
	if n = agentNamed(m.stores[e.b.ID].tree, name); n.ResumeID != codexNewThread {
		t.Fatalf("conversation %q", n.ResumeID)
	}
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	send := &fakeSend{}
	m.leadSendFn = send.send
	closeAuto = false
	wasTimer := closeTimer
	closeTimer = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	t.Cleanup(func() { closeAuto, closeTimer = true, wasTimer })
	selectAgent(t, m, name)
	colon(m, "close")
	if m.closing.phase != closeConfirm || m.closing.oldID != codexNewThread {
		t.Fatalf("no question: %v %q", m.closing.phase, m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	if m.closing.phase != closeWaiting {
		t.Fatalf("after y: phase %v, notice %q", m.closing.phase, m.notice)
	}
	if sent := send.all(); len(sent) != 1 || sent[0].text != closeWrapUpCodex(false, "") {
		t.Errorf("typed %v", sent)
	}
}

// A project's close holds the close of a Claude agent while Claude Code's
// list fails, even with a slot free: it starts once a list worked again.
func TestAProjectCloseHoldsAClaudeAgentWhileClaudesListFails(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	p := r.a.ID
	key := ""
	for _, x := range m.agents.RestartRows() {
		if x.ListID == closeIDs["spec"] {
			key = x.Key
		}
	}
	if key == "" {
		t.Fatal("no row of spec")
	}
	a, b, c := fakeItem(p, "a", false, closeWaiting), fakeItem(p, "b", false, closeWaiting), fakeItem(p, "c", false, closeWaiting)
	spec := &closeItem{key: key, name: "spec"}
	m.closeAll = &closeBatch{projectID: p, project: "proj", items: []*closeItem{a, b, c, spec}}
	m.closeAllStep()
	if spec.run != nil {
		t.Fatal("spec started past the limit")
	}
	r.claudeEnv.set("agents.fail", "1000000")
	r.poll(t)
	if !m.agents.ClaudeListUnread() {
		t.Fatal("the list did not fail")
	}
	a.run.phase = closeNone
	m.closeAllStep()
	if spec.run != nil {
		t.Fatalf("spec started while Claude Code's list fails: %+v", spec.run)
	}
	if m.closeAll == nil || a.done != true {
		t.Fatalf("the run: %+v", m.closeAll)
	}
	r.claudeEnv.set("agents.fail", "0")
	r.poll(t)
	m.closeAllStep()
	if spec.run == nil {
		t.Fatalf("spec did not start once the list worked; notice %q", m.notice)
	}
}
