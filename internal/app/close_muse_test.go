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
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	museOldID   = "01a286a5-e6bd-7522-90f9-08f98ffb5131"
	museNewPane = "%2"
	museNewPID  = 72001
	museTop     = "── Voice input (⌥ + v to start) ────────────────────────────────────────────────"
	museRule    = "────────────────────────────────────────────────────────────────────────────────"
	museStatus  = "  muse-large · ~/wt-mu · Auto-review"
	museIdle    = "\n  Muse Code 1.4.28\n\n" + museTop + "\n❯\n" + museRule + "\n" + museStatus + "\n"
	museWorking = "\n❯ Arbor's :close: wrap up\n\n◆ Thinking (3s · esc to interrupt)\n\n" + museTop + "\n❯\n" + museRule + "\n" + museStatus + "\n"
)

func museAnswered(lines ...string) string {
	return "\n❯ Arbor's :close: wrap up this session, starting \"Memory:\", \"Git:\", \"Open loops:\": what you saved\n\n◆ " + strings.Join(lines, "\n  ") +
		"\n\n◆ Worked for 12s · 5:12 PM · 17/Dec\n\n" + museTop + "\n❯\n" + museRule + "\n" + museStatus + "\n"
}

type museCloseEnv struct {
	*deskEnv
	name, wt string
	send     *fakeSend
	stops    int
	starts   []string
	screen   string
}

func musePaneLineIn(name, pane, dir string) string {
	k := programs.ByID(programs.IDMuse)
	return name + "\t" + pane + "\t" + k.Process() + "\t" + dir + "\t1700000000\t/usr/bin/env " + k.Program
}

func newMuseCloseEnv(t *testing.T) *museCloseEnv {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	e := newDeskEnv(t)
	canStart(e.m)
	name := "wt-mu"
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	sdir := filepath.Join(home, ".local", "share", "muse", "sessions", "2026", "12", "17", museOldID)
	for path, body := range map[string]string{
		filepath.Join(sdir, "session.jsonl"): `{"payload":{"kind":"metadata","record":{"workspace_root":"` + wt + `"}}}` + "\n",
		filepath.Join(sdir, ".session.lock"): "",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	k := programs.ByID(programs.IDMuse)
	e.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: e.a.ID,
		Model: "muse-large", Skip: true,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 72000, Start: listedStart, Server: name}})
	e.m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(musePaneLineIn(name, "%1", wt))
	setCapture(t, museIdle)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	c := &museCloseEnv{deskEnv: e, name: name, wt: wt, send: &fakeSend{}, screen: museIdle}
	n := c.node(t)
	if n.AgentRuntime != k.Runtime || n.AgentModel != "muse-large" || !n.SkipPermissions {
		t.Fatalf("the record: %+v", n)
	}
	n.ResumeID = museOldID
	m := e.m
	m.leadSendFn = c.send.send
	t.Cleanup(func() { m.keeper().shutdown() })
	closeAuto = false
	t.Cleanup(func() { closeAuto = true })
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	wasStop, wasStart, wasTimer, wasScreen := closeStop, closeStartMuse, closeTimer, closeAgyScreen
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
	closeStartMuse = func(*Model) func(context.Context, string, string, bool, string) (agentsview.AntigravityFresh, error) {
		return func(_ context.Context, dir, name string, skip bool, greeting string) (agentsview.AntigravityFresh, error) {
			s := "no-skip"
			if skip {
				s = "skip"
			}
			c.starts = append(c.starts, dir+" "+name+" "+s+" "+greeting)
			return agentsview.AntigravityFresh{Started: tmuxdesk.Started{Name: name, Pane: museNewPane, PID: museNewPID}}, nil
		}
	}
	closeAgyScreen = func(*Model) func(context.Context, string) (string, error) {
		return func(_ context.Context, pane string) (string, error) {
			if pane != "%1" {
				t.Errorf("read the screen of pane %s", pane)
			}
			return c.screen, nil
		}
	}
	closeTimer = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	t.Cleanup(func() { closeStop, closeStartMuse, closeTimer, closeAgyScreen = wasStop, wasStart, wasTimer, wasScreen })
	return c
}

func (c *museCloseEnv) node(t *testing.T) *tree.Node {
	t.Helper()
	n := agentNamed(c.m.tree, c.name)
	if n == nil {
		t.Fatalf("no record of %s", c.name)
	}
	return n
}

func (c *museCloseEnv) show(t *testing.T, screen string) {
	t.Helper()
	c.screen = screen
	setCapture(t, screen)
	c.poll(t)
	for _, r := range c.m.closeRuns() {
		r.busy = false
	}
	closeStep(c.m, c.m.closeAfterPoll())
}

func (c *museCloseEnv) ask(t *testing.T) {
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

func TestCloseAMuseCodeAgentStartsItInANewSession(t *testing.T) {
	c := newMuseCloseEnv(t)
	m := c.m
	c.ask(t)
	c.show(t, museIdle)
	if c.stops != 0 || m.closing.phase != closeWaiting {
		t.Fatalf("stopped before the wrap-up ran: %d %v %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, museWorking)
	c.show(t, museAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
	if c.stops != 1 {
		t.Fatalf("stops %d, phase %v, notice %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, museIdle)
	if len(c.starts) != 1 || c.starts[0] != c.wt+" "+c.name+" skip " {
		t.Fatalf("starts %v, phase %v, notice %q", c.starts, m.closing.phase, m.notice)
	}
	n := c.node(t)
	if n.ResumeID != "" || len(n.PrevResumeIDs) != 1 || n.PrevResumeIDs[0] != museOldID {
		t.Errorf("sessions: now %q, earlier %v", n.ResumeID, n.PrevResumeIDs)
	}
	if n.Process.TmuxSession != c.name || n.Process.TmuxPane != museNewPane || n.Process.TmuxPID != museNewPID || n.Paused || n.StoppedByRestart {
		t.Errorf("process: %+v paused %v stopped %v", n.Process, n.Paused, n.StoppedByRestart)
	}
	if m.closing.phase != closeNone || m.notice != "Closed "+c.name+": it starts again as a new session" {
		t.Errorf("after: %v %q", m.closing.phase, m.notice)
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "started again as a new Muse Code session; its old session ") || !strings.Contains(string(data), "stays on disk (muse resume ") {
		t.Errorf("log:\n%s", data)
	}
}

func TestCloseAMuseCodeAgentWaitsOnAQuestion(t *testing.T) {
	c := newMuseCloseEnv(t)
	c.ask(t)
	c.show(t, museWorking)
	c.show(t, museAnswered("You are on main. Should I commit there, or make a branch first?"))
	c.show(t, museAnswered("You are on main. Should I commit there, or make a branch first?"))
	if c.stops != 0 || len(c.starts) != 0 || c.m.closing.phase != closeWaiting {
		t.Fatalf("a question: stops %d starts %v phase %v notice %q", c.stops, c.starts, c.m.closing.phase, c.m.notice)
	}
}

func TestCloseOnAMuseCodeAgentWhoseSessionIsUnknownTypesNothing(t *testing.T) {
	c := newMuseCloseEnv(t)
	c.node(t).ResumeID = ""
	selectAgent(t, c.m, c.name)
	colon(c.m, "close")
	if c.m.closing.phase == closeConfirm || len(c.send.all()) != 0 || !strings.Contains(c.m.notice, "Muse Code session") {
		t.Errorf("phase %v typed %v notice %q", c.m.closing.phase, c.send.all(), c.m.notice)
	}
}
