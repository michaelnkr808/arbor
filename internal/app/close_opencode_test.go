package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	ocOldID   = "ses_0mNAf4wUvYcnSABl0QWj1jFsIh"
	ocNewPane = "%2"
	ocNewPID  = 72001
	ocBox     = "  ┃\n  ┃\n  ┃\n  ┃  Build · Big Pickle OpenCode\n  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\n"
	ocIdleRow = "  ~/code/app:main                                    12.3K (6%)  ctrl+p commands\n"
	ocWorkRow = "   ⬝⬝■■⬝⬝⬝⬝ esc interrupt               ↓ 1 shell · 12.3K (6%)  ctrl+p commands\n"
)

func ocCloseScreen(status string, lines ...string) string {
	return "  ┃  Arbor's :close: wrap up this session\n\n" + strings.Join(lines, "\n") + "\n\n     ▣  Build · Big Pickle · 10.0s\n\n" + ocBox + status
}

type ocCloseEnv struct {
	*deskEnv
	name, wt string
	send     *fakeSend
	stops    int
	starts   []string
	screen   string
}

func ocPaneLineIn(name, pane, dir string) string {
	return name + "\t" + pane + "\topencode\t" + dir + "\t1700000000\t/usr/bin/env -u A OPENCODE_CONFIG=/h/x.json /opt/bin/opencode --standalone --session " + ocOldID
}

func newOCCloseEnv(t *testing.T) *ocCloseEnv {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	e := newDeskEnv(t)
	canStart(e.m)
	name := "wt-oc"
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	k := programs.ByID(programs.IDOpenCode)
	idle := ocCloseScreen(ocIdleRow, "     earlier work")
	e.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: e.a.ID,
		Model: "opencode/big-pickle", Conv: ocOldID,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 72000, Start: listedStart, Server: name}})
	e.m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(ocPaneLineIn(name, "%1", wt))
	setCapture(t, idle)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	c := &ocCloseEnv{deskEnv: e, name: name, wt: wt, send: &fakeSend{}, screen: idle}
	n := c.node(t)
	if n.AgentRuntime != k.Runtime || n.AgentModel != "opencode/big-pickle" || n.ResumeID != ocOldID {
		t.Fatalf("the record: %+v", n)
	}
	m := e.m
	m.leadSendFn = c.send.send
	t.Cleanup(func() { m.keeper().shutdown() })
	closeAuto = false
	t.Cleanup(func() { closeAuto = true })
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	wasStop, wasStart, wasTimer, wasScreen := closeStop, closeStartOpenCode, closeTimer, closeOpenCodeScreen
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
	closeStartOpenCode = func(*Model) func(context.Context, string, string, string) (tmuxdesk.Started, error) {
		return func(_ context.Context, dir, name, id string) (tmuxdesk.Started, error) {
			c.starts = append(c.starts, dir+" "+name+" "+id)
			return tmuxdesk.Started{Name: name, Pane: ocNewPane, PID: ocNewPID, SessionID: id}, nil
		}
	}
	closeOpenCodeScreen = func(*Model) func(context.Context, string) (string, error) {
		return func(_ context.Context, pane string) (string, error) {
			if pane != "%1" {
				t.Errorf("read the screen of pane %s", pane)
			}
			return c.screen, nil
		}
	}
	closeTimer = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	t.Cleanup(func() {
		closeStop, closeStartOpenCode, closeTimer, closeOpenCodeScreen = wasStop, wasStart, wasTimer, wasScreen
	})
	return c
}

func (c *ocCloseEnv) node(t *testing.T) *tree.Node {
	t.Helper()
	n := agentNamed(c.m.tree, c.name)
	if n == nil {
		t.Fatalf("no record of %s", c.name)
	}
	return n
}

func (c *ocCloseEnv) show(t *testing.T, screen string) {
	t.Helper()
	c.screen = screen
	setCapture(t, screen)
	c.poll(t)
	for _, r := range c.m.closeRuns() {
		r.busy = false
	}
	closeStep(c.m, c.m.closeAfterPoll())
}

func (c *ocCloseEnv) ask(t *testing.T) {
	t.Helper()
	m := c.m
	selectAgent(t, m, c.name)
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	if m.closing.phase != closeWaiting {
		t.Fatalf("after y: phase %v, notice %q", m.closing.phase, m.notice)
	}
	if sent := c.send.all(); len(sent) != 1 || sent[0].text != closeWrapUpCodex(false, "") || sent[0].pane != "%1" {
		t.Fatalf("typed %v", sent)
	}
}

func TestCloseAnOpenCodeAgentStartsItInANewSessionArborNamed(t *testing.T) {
	c := newOCCloseEnv(t)
	m := c.m
	c.ask(t)
	c.show(t, ocCloseScreen(ocWorkRow, "     Looking back over the session"))
	if c.stops != 0 || m.closing.phase != closeWaiting {
		t.Fatalf("stopped while it worked: %d %v %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, ocCloseScreen(ocIdleRow, "     Memory: a dated entry in NOTES.md", "     Git: nothing to commit", "     Open loops: none"))
	if c.stops != 1 {
		t.Fatalf("stops %d, phase %v, notice %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, ocCloseScreen(ocIdleRow, "     Memory: a dated entry in NOTES.md", "     Git: nothing to commit", "     Open loops: none"))
	if len(c.starts) != 1 {
		t.Fatalf("starts %v, phase %v, notice %q", c.starts, m.closing.phase, m.notice)
	}
	parts := strings.Fields(c.starts[0])
	if len(parts) != 3 || parts[0] != c.wt || parts[1] != c.name || !tmuxdesk.OpenCodeSessionID(parts[2]) || parts[2] == ocOldID {
		t.Fatalf("start %q", c.starts[0])
	}
	n := c.node(t)
	if n.ResumeID != parts[2] || len(n.PrevResumeIDs) != 1 || n.PrevResumeIDs[0] != ocOldID {
		t.Errorf("sessions: now %q, earlier %v", n.ResumeID, n.PrevResumeIDs)
	}
	if n.Process.TmuxSession != c.name || n.Process.TmuxPane != ocNewPane || n.Process.TmuxPID != ocNewPID || n.Paused || n.StoppedByRestart {
		t.Errorf("process: %+v paused %v stopped %v", n.Process, n.Paused, n.StoppedByRestart)
	}
	if m.closing.phase != closeNone || m.notice != "Closed "+c.name+": it starts again as a new session" {
		t.Errorf("after: %v %q", m.closing.phase, m.notice)
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "started again as a new OpenCode session "+parts[2]) || !strings.Contains(string(data), "opencode --session "+ocOldID) {
		t.Errorf("log:\n%s", data)
	}
}

func TestCloseAnOpenCodeAgentWaitsOnAQuestion(t *testing.T) {
	c := newOCCloseEnv(t)
	c.ask(t)
	q := ocCloseScreen(ocIdleRow, "     You are on main. Should I commit there, or make a branch first?")
	c.show(t, q)
	c.show(t, q)
	if c.stops != 0 || len(c.starts) != 0 || c.m.closing.phase != closeWaiting {
		t.Fatalf("a question: stops %d starts %v phase %v notice %q", c.stops, c.starts, c.m.closing.phase, c.m.notice)
	}
}

func TestCloseRefusesAnOpenCodeAgentInASessionArborDidNotName(t *testing.T) {
	c := newOCCloseEnv(t)
	m := c.m
	c.node(t).ResumeID = ""
	selectAgent(t, m, c.name)
	colon(m, "close")
	if m.closing.phase == closeConfirm || !strings.Contains(m.notice, "Arbor doesn't know which OpenCode session it is in") {
		t.Errorf("phase %v notice %q", m.closing.phase, m.notice)
	}
	if len(c.send.all()) != 0 || c.stops != 0 || len(c.starts) != 0 {
		t.Errorf("typed %v stops %d starts %v", c.send.all(), c.stops, c.starts)
	}
}

func ocRealScreen(t *testing.T, path ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		t.Fatal(err)
	}
	return ansi.Strip(string(b))
}

func TestCloseAnOpenCodeAgentFinishesOnAWrapUpWithNoUsageInItsFooter(t *testing.T) {
	c := newOCCloseEnv(t)
	m := c.m
	c.ask(t)
	c.show(t, ocCloseScreen(ocWorkRow, "     Looking back over the session"))
	wrapUp := ocRealScreen(t, "..", "tmuxdesk", "testdata", "opencode", "session-wrapup-120.ansi")
	c.show(t, wrapUp)
	if c.stops != 1 {
		t.Fatalf("stops %d, phase %v, notice %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, wrapUp)
	if len(c.starts) != 1 || m.notice != "Closed "+c.name+": it starts again as a new session" {
		t.Errorf("starts %v, phase %v, notice %q", c.starts, m.closing.phase, m.notice)
	}
}

func TestCloseOfAnOpenCodeAgentGivesUpWaitingForTheWrapUpAndLeavesItAsItWas(t *testing.T) {
	c := newOCCloseEnv(t)
	m := c.m
	c.ask(t)
	c.show(t, ocCloseScreen(ocWorkRow, "     Looking back over the session"))
	later := time.Now().Add(closeWait + time.Minute)
	m.one.now = func() time.Time { return later }
	c.show(t, ocCloseScreen(ocWorkRow, "     Still looking"))
	if c.stops != 0 || len(c.starts) != 0 || m.closing.phase != closeNone {
		t.Fatalf("stops %d starts %v phase %v notice %q", c.stops, c.starts, m.closing.phase, m.notice)
	}
	if !strings.HasPrefix(m.notice, "Close of "+c.name+" gave up waiting for the wrap-up") || !strings.HasSuffix(m.notice, "nothing was restarted and the agent was left as it was") {
		t.Errorf("notice %q", m.notice)
	}
	if n := c.node(t); n.ResumeID != ocOldID || n.Paused || n.StoppedByRestart || n.Process.TmuxPane != "%1" {
		t.Errorf("record %+v", n)
	}
}

func TestCloseOnAnOpenCodeAgentAtItsHomeScreenAsksAndOnADraftSaysSo(t *testing.T) {
	c := newOCCloseEnv(t)
	m := c.m
	c.screen = ocRealScreen(t, "..", "agentsview", "testdata", "opencode", "home-120.txt")
	setCapture(t, c.screen)
	c.poll(t)
	selectAgent(t, m, c.name)
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("at the home screen: phase %v notice %q", m.closing.phase, m.notice)
	}

	c = newOCCloseEnv(t)
	m = c.m
	c.screen = ocRealScreen(t, "..", "agentsview", "testdata", "opencode", "idle-draft-120.txt")
	setCapture(t, c.screen)
	c.poll(t)
	selectAgent(t, m, c.name)
	colon(m, "close")
	if m.closing.phase == closeConfirm || m.notice != "Not closed: "+c.name+": it has a draft in its box" {
		t.Errorf("a draft: phase %v notice %q", m.closing.phase, m.notice)
	}
	command(m, "restart "+c.name)
	if m.notice != "Not restarted: "+c.name+": it has a draft in its box" {
		t.Errorf("restart on a draft: %q", m.notice)
	}
	if len(c.send.all()) != 0 || c.stops != 0 || len(c.starts) != 0 {
		t.Errorf("typed %v stops %d starts %v", c.send.all(), c.stops, c.starts)
	}
}
