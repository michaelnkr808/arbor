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
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

const (
	gkOldID   = "5b6c7d8e-4444-4abc-9def-0123456789ab"
	gkNewPane = "%2"
	gkNewPID  = 73001
)

func gkScreen(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "tmuxdesk", "testdata", "grok", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type gkCloseEnv struct {
	*deskEnv
	name, wt string
	send     *fakeSend
	stops    int
	starts   []string
	screen   string
}

func newGKCloseEnv(t *testing.T) *gkCloseEnv {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	e := newDeskEnv(t)
	canStart(e.m)
	name := "wt-gk"
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	k := programs.ByID(programs.IDGrok)
	idle := gkScreen(t, "turn-finished")
	e.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: e.a.ID, Conv: gkOldID,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 73000, Start: listedStart, Server: name}})
	e.m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(name + "\t%1\tgrok\t" + wt + "\t1700000000\t/opt/bin/grok --session-id " + gkOldID)
	setCapture(t, idle)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	c := &gkCloseEnv{deskEnv: e, name: name, wt: wt, send: &fakeSend{}, screen: idle}
	n := agentNamed(c.m.tree, name)
	if n == nil || n.AgentRuntime != k.Runtime || n.ResumeID != gkOldID {
		t.Fatalf("the record: %+v", n)
	}
	m := e.m
	m.leadSendFn = c.send.send
	t.Cleanup(func() { m.keeper().shutdown() })
	closeAuto = false
	t.Cleanup(func() { closeAuto = true })
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	wasStop, wasStart, wasTimer, wasScreen := closeStop, closeStartGrok, closeTimer, closeGrokScreen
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
	closeStartGrok = func(*Model) func(context.Context, string, string, string) (tmuxdesk.Started, error) {
		return func(_ context.Context, dir, name, id string) (tmuxdesk.Started, error) {
			c.starts = append(c.starts, dir+" "+name+" "+id)
			return tmuxdesk.Started{Name: name, Pane: gkNewPane, PID: gkNewPID, SessionID: id}, nil
		}
	}
	closeGrokScreen = func(*Model) func(context.Context, string) (string, error) {
		return func(_ context.Context, pane string) (string, error) {
			if pane != "%1" {
				t.Errorf("read the screen of pane %s", pane)
			}
			return c.screen, nil
		}
	}
	closeTimer = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	t.Cleanup(func() {
		closeStop, closeStartGrok, closeTimer, closeGrokScreen = wasStop, wasStart, wasTimer, wasScreen
	})
	return c
}

func (c *gkCloseEnv) show(t *testing.T, screen string) {
	t.Helper()
	c.screen = screen
	setCapture(t, screen)
	c.poll(t)
	for _, r := range c.m.closeRuns() {
		r.busy = false
	}
	closeStep(c.m, c.m.closeAfterPoll())
}

func (c *gkCloseEnv) ask(t *testing.T) {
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

func TestCloseAGrokBuildAgentStartsItInANewSessionArborNamed(t *testing.T) {
	c := newGKCloseEnv(t)
	m := c.m
	c.ask(t)
	c.show(t, gkScreen(t, "turn-thinking"))
	if c.stops != 0 || m.closing.phase != closeWaiting {
		t.Fatalf("stopped while it worked: %d %v %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, gkScreen(t, "turn-finished"))
	c.show(t, gkScreen(t, "turn-finished"))
	if c.stops != 0 || len(c.starts) != 0 {
		t.Fatalf("an answer without the wrap-up's last lines ended the close: stops %d starts %v", c.stops, c.starts)
	}
	done := gkScreen(t, "turn-wrapup-answer")
	c.show(t, done)
	if c.stops != 1 {
		t.Fatalf("stops %d, phase %v, notice %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, done)
	if len(c.starts) != 1 {
		t.Fatalf("starts %v, phase %v, notice %q", c.starts, m.closing.phase, m.notice)
	}
	parts := strings.Fields(c.starts[0])
	if len(parts) != 3 || parts[0] != c.wt || parts[1] != c.name || !tmuxdesk.NamedSessionID(programs.ByID(programs.IDGrok), parts[2]) || parts[2] == gkOldID {
		t.Fatalf("start %q", c.starts[0])
	}
	n := agentNamed(m.tree, c.name)
	if n.ResumeID != parts[2] || len(n.PrevResumeIDs) != 1 || n.PrevResumeIDs[0] != gkOldID {
		t.Errorf("sessions: now %q, earlier %v", n.ResumeID, n.PrevResumeIDs)
	}
	if n.Process.TmuxPane != gkNewPane || n.Process.TmuxPID != gkNewPID || n.Paused || n.StoppedByRestart {
		t.Errorf("process: %+v paused %v stopped %v", n.Process, n.Paused, n.StoppedByRestart)
	}
	if m.closing.phase != closeNone || m.notice != "Closed "+c.name+": it starts again as a new session" {
		t.Errorf("after: %v %q", m.closing.phase, m.notice)
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "started again as a new Grok Build session ") || !strings.Contains(string(data), "stays in Grok Build (grok --resume ") {
		t.Errorf("log:\n%s", data)
	}
}

func TestGrokBuildsAnswerIsReadAboveItsBox(t *testing.T) {
	got := tmuxdesk.GrokAnswer(gkScreen(t, "turn-wrapup-answer"))
	if !closeAgyDone(got) || strings.Contains(got, "Worked for") {
		t.Errorf("answer %q", got)
	}
	if closeAgyDone(tmuxdesk.GrokAnswer(gkScreen(t, "turn-finished"))) {
		t.Error("a one-line answer read as the wrap-up's")
	}
}
