package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/musecli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	museFolderA = "01a286a7-2293-7762-b920-4b09f3b98ce6"
	museFolderB = "01a286ac-1157-75e3-8603-a4c153e25493"
	museFolderC = "01a286b3-9561-73c0-91de-6d3e27c891f9"
	museFolderD = "01a286c1-0b1f-7a52-8d7e-2f6b9f0c4d11"
)

type museFolderEnv struct {
	*museCloseEnv
	data  string
	ends  map[string]func()
	panes []string
}

func (c *museFolderEnv) session(t *testing.T, id string, pid int) {
	t.Helper()
	sdir := filepath.Join(c.data, "sessions", "2026", "12", "17", id)
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"session.jsonl": `{"payload":{"kind":"metadata","record":{"workspace_root":"` + c.wt + `"}}}` + "\n",
		".session.lock": "pid=" + strconv.Itoa(pid) + "\nhost=" + musecli.Host() + "\n",
	} {
		if err := os.WriteFile(filepath.Join(sdir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func (c *museFolderEnv) runs(t *testing.T, name, id string) (pid int, start string) {
	t.Helper()
	pid, end := testkit.Process(t, "muse")
	start, err := claudecode.PSStart(pid)
	if err != nil {
		t.Fatal(err)
	}
	c.ends[name] = end
	c.session(t, id, pid)
	return pid, start
}

func (c *museFolderEnv) recordOf(t *testing.T, name string) *tree.Node {
	t.Helper()
	n := agentNamed(c.m.tree, name)
	if n == nil {
		t.Fatalf("no record of %s", name)
	}
	return n
}

func newMuseFolderEnv(t *testing.T, agents ...[2]string) *museFolderEnv {
	t.Helper()
	base := newMuseCloseEnv(t)
	home, _ := os.UserHomeDir()
	c := &museFolderEnv{museCloseEnv: base, data: filepath.Join(home, ".local", "share", "muse"), ends: map[string]func(){}}
	c.wt = c.a.Path
	k := programs.ByID(programs.IDMuse)
	names := []string{}
	for i, a := range agents {
		name, pane := a[0], "%1"+strconv.Itoa(i)
		pid, start := c.runs(t, name, a[1])
		c.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: c.a.ID,
			Model: "muse-large", Skip: true, Dir: c.a.Path, Pane: pane, PID: pid, Start: start})
		c.m.agents.Inner().Polling = false
		names, c.panes = append(names, name), append(c.panes, musePaneLineIn(name, pane, c.a.Path))
	}
	c.setSessions(names...)
	c.setPanes(c.panes...)
	c.poll(t)
	wasStop := closeStop
	closeStop = func(m *Model, key string) tea.Cmd {
		cmd := wasStop(m, key)
		return func() tea.Msg {
			c.ends[strings.TrimPrefix(key, "muse:")]()
			return cmd()
		}
	}
	closeAgyScreen = func(*Model) func(context.Context, string) (string, error) {
		return func(context.Context, string) (string, error) { return c.screen, nil }
	}
	t.Cleanup(func() { closeStop = wasStop })
	return c
}

func (c *museFolderEnv) closes(t *testing.T, name, oldID, newID string) {
	t.Helper()
	m := c.m
	typed := len(c.send.all())
	c.starts, c.stops = nil, 0
	pane := "%9" + name[len(name)-1:]
	closeStartMuse = func(*Model) func(context.Context, string, string, bool, string) (agentsview.AntigravityFresh, error) {
		return func(_ context.Context, dir, asked string, _ bool, _ string) (agentsview.AntigravityFresh, error) {
			c.starts = append(c.starts, dir+" "+asked)
			pid, _ := c.runs(t, asked, newID)
			return agentsview.AntigravityFresh{Started: tmuxdesk.Started{Name: asked, Pane: pane, PID: pid}}, nil
		}
	}
	c.show(t, museIdle)
	selectAgent(t, m, name)
	colon(m, "close")
	if m.closing.phase != closeConfirm {
		t.Fatalf("%s: no question: %q", name, m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	if len(c.send.all()) != typed+1 {
		t.Fatalf("%s: typed %v", name, c.send.all())
	}
	c.show(t, museIdle)
	c.show(t, museWorking)
	c.show(t, museAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
	c.show(t, museIdle)
	if len(c.starts) != 1 || c.starts[0] != c.a.Path+" "+name {
		t.Fatalf("%s: starts %v, stops %d, phase %v, notice %q", name, c.starts, c.stops, m.closing.phase, m.notice)
	}
	n := c.recordOf(t, name)
	if !slices.Equal(n.PrevResumeIDs, []string{oldID}) || n.ResumeID == oldID || n.Paused || n.StoppedByRestart {
		t.Fatalf("%s: record %+v", name, n)
	}
	for i, l := range c.panes {
		if strings.HasPrefix(l, name+"\t") {
			c.panes[i] = musePaneLineIn(name, pane, c.a.Path)
		}
	}
	c.setPanes(c.panes...)
	c.poll(t)
	c.poll(t)
	if n := c.recordOf(t, name); n.ResumeID != newID {
		t.Errorf("%s: after the close its session is %q, want %s", name, n.ResumeID, newID)
	}
}

func TestTwoMuseCodeAgentsInTheProjectFolderAreEachClosedAsThemselves(t *testing.T) {
	c := newMuseFolderEnv(t, [2]string{"mu-a", museFolderA}, [2]string{"mu-b", museFolderB})
	if a, b := c.recordOf(t, "mu-a").ResumeID, c.recordOf(t, "mu-b").ResumeID; a != museFolderA || b != museFolderB {
		t.Fatalf("learned %q and %q", a, b)
	}
	c.closes(t, "mu-a", museFolderA, museFolderC)
	if b := c.recordOf(t, "mu-b"); b.ResumeID != museFolderB || len(b.PrevResumeIDs) != 0 {
		t.Errorf("the other agent after the close: %+v", b)
	}
	c.closes(t, "mu-b", museFolderB, museFolderD)
	if a := c.recordOf(t, "mu-a"); a.ResumeID != museFolderC {
		t.Errorf("the first agent after the second close: %+v", a)
	}
}

func TestAMuseCodeLeadInTheProjectFolderIsClosedAsItself(t *testing.T) {
	c := newMuseFolderEnv(t, [2]string{"mu-a", museFolderA}, [2]string{"mu-b", museFolderB})
	selectAgent(t, c.m, "mu-a")
	command(c.m, "lead")
	if leadOf(c.deskEnv) != "mu-a" || strings.Contains(c.m.notice, "can't close") {
		t.Fatalf("lead %q, notice %q", leadOf(c.deskEnv), c.m.notice)
	}
	c.closes(t, "mu-a", museFolderA, museFolderC)
	if leadOf(c.deskEnv) != "mu-a" {
		t.Errorf("after the close the lead is %q", leadOf(c.deskEnv))
	}
}

func TestCloseTypesNothingWhenArborCantTellWhichSessionAMuseCodeAgentHasOpen(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, c *museFolderEnv, pid int){
		"two sessions":       func(t *testing.T, c *museFolderEnv, pid int) { c.session(t, museFolderC, pid) },
		"another process's":  func(t *testing.T, c *museFolderEnv, pid int) { c.session(t, museFolderA, os.Getpid()) },
		"a lock left behind": func(t *testing.T, c *museFolderEnv, pid int) { c.old(t, museFolderA) },
	} {
		t.Run(name, func(t *testing.T) {
			c := newMuseFolderEnv(t, [2]string{"mu-a", museFolderA}, [2]string{"mu-b", museFolderB})
			spoil(t, c, c.recordOf(t, "mu-a").Process.TmuxPID)
			selectAgent(t, c.m, "mu-a")
			colon(c.m, "close")
			if c.m.closing.phase == closeConfirm || len(c.send.all()) != 0 || !strings.Contains(c.m.notice, "Arbor can't tell which Muse Code session is this agent's") {
				t.Errorf("phase %v typed %v notice %q", c.m.closing.phase, c.send.all(), c.m.notice)
			}
		})
	}
}

func (c *museFolderEnv) old(t *testing.T, id string) {
	t.Helper()
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(c.data, "sessions", "2026", "12", "17", id, ".session.lock"), at, at); err != nil {
		t.Fatal(err)
	}
}

func (c *museFolderEnv) upToTheStop(t *testing.T, name string) {
	t.Helper()
	pid := c.recordOf(t, name).Process.TmuxPID
	c.show(t, museIdle)
	selectAgent(t, c.m, name)
	colon(c.m, "close")
	if c.m.closing.phase != closeConfirm {
		t.Fatalf("no question: %q", c.m.notice)
	}
	closeStep(c.m, pressCmd(c.m, "y"))
	c.show(t, museIdle)
	c.show(t, museWorking)
	c.session(t, museFolderC, pid)
}

func TestCloseEndsTheSessionAMuseCodeAgentIsInAtTheStop(t *testing.T) {
	c := newMuseFolderEnv(t, [2]string{"mu-a", museFolderA}, [2]string{"mu-b", museFolderB})
	closeStartMuse = func(*Model) func(context.Context, string, string, bool, string) (agentsview.AntigravityFresh, error) {
		return func(_ context.Context, _, asked string, _ bool, _ string) (agentsview.AntigravityFresh, error) {
			pid, _ := c.runs(t, asked, museFolderD)
			return agentsview.AntigravityFresh{Started: tmuxdesk.Started{Name: asked, Pane: "%91", PID: pid}}, nil
		}
	}
	c.upToTheStop(t, "mu-a")
	c.session(t, museFolderA, 0)
	c.show(t, museAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
	c.show(t, museIdle)
	n := c.recordOf(t, "mu-a")
	if c.stops != 1 || c.m.closing.phase != closeNone || !slices.Equal(n.PrevResumeIDs, []string{museFolderC}) || n.ResumeID != museFolderD {
		t.Fatalf("stops %d phase %v notice %q record %+v", c.stops, c.m.closing.phase, c.m.notice, n)
	}
}

func TestCloseStopsNothingWhenTwoSessionsFitAtTheStop(t *testing.T) {
	c := newMuseFolderEnv(t, [2]string{"mu-a", museFolderA}, [2]string{"mu-b", museFolderB})
	was := closeStop
	closeStop = func(m *Model, key string) tea.Cmd { return m.tv.StopToStartAgain(key) }
	t.Cleanup(func() { closeStop = was })
	c.upToTheStop(t, "mu-a")
	c.show(t, museAnswered("Memory: NOTES.md", "Git: abc1234 Wrap up", "Open loops: none"))
	n := c.recordOf(t, "mu-a")
	if n.Paused || n.StoppedByRestart || n.ResumeID != museFolderA || !strings.Contains(c.m.notice, "Not closed: ") || !strings.Contains(c.m.notice, "more than one session lock") {
		t.Errorf("notice %q record %+v", c.m.notice, n)
	}
}
