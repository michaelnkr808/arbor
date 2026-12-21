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
	agyOldID   = "6f1f0d7e-1d2c-4b3a-8a9b-0c1d2e3f4a5b"
	agyNewPane = "%2"
	agyNewPID  = 71001
	agyRule    = "────────────────────────────────────────────────────────────────────────────────"
	agyStatus  = "                          accept-edits · Gemini 4 Hydrogen · high"
	agyIdle    = "\n  Antigravity CLI 1.5.29\n\n" + agyRule + "\n> Accept-edits mode: file edits auto-approved (shift+tab to cycle)\n" + agyRule + "\n? for shortcuts" + agyStatus + "\n"
	agyWorking = "\n> Arbor's :close: wrap up\n\nGenerating...\n\n" + agyRule + "\n> Accept-edits mode: file edits auto-approved (shift+tab to cycle)\n" + agyRule + "\nesc to cancel  " + agyStatus + "\n"
)

// agyAnswered is the idle screen after the agent answered the wrap-up with
// these lines.
func agyAnswered(lines ...string) string {
	return "\n> Arbor's :close: wrap up this session, starting \"Memory:\", \"Git:\", \"Open loops:\": what you saved\n\n" + strings.Join(lines, "\n") +
		"\n\n" + agyRule + "\n> Accept-edits mode: file edits auto-approved (shift+tab to cycle)\n" + agyRule + "\n? for shortcuts" + agyStatus + "\n"
}

// agyCloseEnv is :close on an Antigravity agent Arbor started in a worktree of its own,
// whose conversation its record knows: Arbor's one-line wrap-up through the
// checked path, the wait read from its screen, the stop :restart makes and a
// start in a new conversation with the same model and skip flag. The fake
// tmux and stand-in starts: no real Antigravity runs.
type agyCloseEnv struct {
	*deskEnv
	name, wt string
	send     *fakeSend
	stops    int
	starts   []string
	screen   string
}

func agyPaneLineIn(name, pane, dir string) string {
	k := programs.ByID(programs.IDAntigravity)
	return name + "\t" + pane + "\t" + k.Process() + "\t" + dir + "\t1700000000\t/usr/bin/env " + k.Program
}

func newAgyCloseEnv(t *testing.T) *agyCloseEnv {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	e := newDeskEnv(t)
	canStart(e.m)
	name := "wt-ag"
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	agy := filepath.Join(home, ".gemini", "antigravity-cli")
	for path, body := range map[string]string{
		filepath.Join(agy, "cache", "last_conversations.json"): `{"` + wt + `": "` + agyOldID + `"}`,
		filepath.Join(agy, "conversations", agyOldID+".db"):    "x",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	k := programs.ByID(programs.IDAntigravity)
	e.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: e.a.ID,
		Model: "gemini-4-hydrogen-low", Skip: true,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 71000, Start: listedStart, Server: name}})
	e.m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(agyPaneLineIn(name, "%1", wt))
	setCapture(t, agyIdle)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	c := &agyCloseEnv{deskEnv: e, name: name, wt: wt, send: &fakeSend{}, screen: agyIdle}
	n := c.node(t)
	if n.AgentRuntime != k.Runtime || n.AgentModel != "gemini-4-hydrogen-low" || !n.SkipPermissions {
		t.Fatalf("the record: %+v", n)
	}
	n.ResumeID = agyOldID
	m := e.m
	m.leadSendFn = c.send.send
	t.Cleanup(func() { m.keeper().shutdown() })
	closeAuto = false
	t.Cleanup(func() { closeAuto = true })
	t.Cleanup(agentsview.SetBackgroundCommands(func(int) ([]string, error) { return nil, nil }))
	wasStop, wasStart, wasTimer, wasScreen := closeStop, closeStartAgy, closeTimer, closeAgyScreen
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
	closeStartAgy = func(*Model) func(context.Context, string, string, bool, string) (agentsview.AntigravityFresh, error) {
		return func(_ context.Context, dir, name string, skip bool, greeting string) (agentsview.AntigravityFresh, error) {
			s := "no-skip"
			if skip {
				s = "skip"
			}
			c.starts = append(c.starts, dir+" "+name+" "+s+" "+greeting)
			return agentsview.AntigravityFresh{Started: tmuxdesk.Started{Name: name, Pane: agyNewPane, PID: agyNewPID}}, nil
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
	t.Cleanup(func() { closeStop, closeStartAgy, closeTimer, closeAgyScreen = wasStop, wasStart, wasTimer, wasScreen })
	return c
}

func (c *agyCloseEnv) node(t *testing.T) *tree.Node {
	t.Helper()
	n := agentNamed(c.m.tree, c.name)
	if n == nil {
		t.Fatalf("no record of %s", c.name)
	}
	return n
}

func (c *agyCloseEnv) show(t *testing.T, screen string) {
	t.Helper()
	c.screen = screen
	setCapture(t, screen)
	c.poll(t)
	for _, r := range c.m.closeRuns() {
		r.busy = false
	}
	closeStep(c.m, c.m.closeAfterPoll())
}

func (c *agyCloseEnv) ask(t *testing.T) {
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

// The close types the one-line wrap-up, waits until the agent is idle with
// the wrap-up's last lines on screen, then starts it again with no
// conversation of its record's: the old one is kept among its earlier ones
// and is not learned again.
func TestCloseAnAntigravityAgentStartsItInANewConversation(t *testing.T) {
	c := newAgyCloseEnv(t)
	m := c.m
	c.ask(t)
	c.show(t, agyIdle)
	if c.stops != 0 || m.closing.phase != closeWaiting {
		t.Fatalf("stopped before the wrap-up ran: %d %v %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, agyWorking)
	c.show(t, agyAnswered("● Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
	if c.stops != 1 {
		t.Fatalf("stops %d, phase %v, notice %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, agyIdle)
	if len(c.starts) != 1 || c.starts[0] != c.wt+" "+c.name+" skip " {
		t.Fatalf("starts %v, phase %v, notice %q", c.starts, m.closing.phase, m.notice)
	}
	n := c.node(t)
	if n.ResumeID != "" || len(n.PrevResumeIDs) != 1 || n.PrevResumeIDs[0] != agyOldID {
		t.Errorf("conversations: now %q, earlier %v", n.ResumeID, n.PrevResumeIDs)
	}
	if n.Process.TmuxSession != c.name || n.Process.TmuxPane != agyNewPane || n.Process.TmuxPID != agyNewPID || n.Paused || n.StoppedByRestart {
		t.Errorf("process: %+v paused %v stopped %v", n.Process, n.Paused, n.StoppedByRestart)
	}
	if m.closing.phase != closeNone || m.notice != "Closed "+c.name+": it starts again as a new conversation" {
		t.Errorf("after: %v %q", m.closing.phase, m.notice)
	}
	c.setPanes(agyPaneLineIn(c.name, agyNewPane, c.wt))
	for i := 0; i < 3; i++ {
		c.poll(t)
	}
	if n := c.node(t); n.ResumeID != "" {
		t.Errorf("after the close its record learned %q", n.ResumeID)
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "started again as a new Antigravity conversation") {
		t.Errorf("log:\n%s", data)
	}
}

// An answer that is no wrap-up (a question in plain words) holds the close:
// nothing is stopped or started.
func TestCloseAnAntigravityAgentWaitsOnAQuestion(t *testing.T) {
	c := newAgyCloseEnv(t)
	c.ask(t)
	c.show(t, agyWorking)
	c.show(t, agyAnswered("● You are on main. Should I commit there, or make a branch first?"))
	c.show(t, agyAnswered("● You are on main. Should I commit there, or make a branch first?"))
	if c.stops != 0 || len(c.starts) != 0 || c.m.closing.phase != closeWaiting {
		t.Fatalf("a question: stops %d starts %v phase %v notice %q", c.stops, c.starts, c.m.closing.phase, c.m.notice)
	}
}

// The wrap-up's own words name its labels, but only lines that start with
// them, in order, at the end of the answer end the wait.
func TestTheAntigravityWrapUpIsDoneOnlyOnItsLastLines(t *testing.T) {
	for answer, want := range map[string]bool{
		"Memory: NOTES.md\nGit: abc1234\nOpen loops: none":                      true,
		"● **Memory:** NOTES.md\n- Git: none\n  to commit\nOpen loops: none":    true,
		"Memory:\", \"Git:\", \"Open loops:\": what you saved and where":        false,
		"Git: abc\nMemory: NOTES.md\nOpen loops: none":                          false,
		"Memory: NOTES.md\nGit: abc\nOpen loops: none\nAnything else?\na\nb\nc": false,
		"": false,
	} {
		if got := closeAgyDone(answer); got != want {
			t.Errorf("%q: %v", answer, got)
		}
	}
}
