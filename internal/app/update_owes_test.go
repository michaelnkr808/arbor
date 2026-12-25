package app

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/machines"
	"github.com/michaelnkr808/arbor/internal/selfupdate"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const waitLine = "Arbor 0.2.0 is in place and reopens when this is through (n leaves that):"

var alphaThere = remoteAgent{machine: "studio", project: "p", id: "claude:a"}

func (e *updateEnv) hold(what string) tea.Cmd {
	e.now = e.now.Add(2 * time.Second)
	cmd := e.m.updateTick(e.now)
	if what != "" {
		e.t.Helper()
		if e.m.Reopen() || cmd != nil {
			e.t.Fatalf("it reopened with %q owed", what)
		}
		e.shows(waitLine)
		e.shows(what)
	}
	return cmd
}

func TestNoReopenWhileArborStillOwesAnAgentSomething(t *testing.T) {
	for _, c := range []struct {
		what     string
		owe, end func(m *Model)
	}{
		{"keen's first message is not typed in yet",
			func(m *Model) {
				send(m, agentsview.AgentStartedMsg{Name: "keen", Program: tmuxdesk.ProgramCodex, Pane: "%9", ProjectID: m.project.ID, FirstMessage: "you are keen"})
			},
			func(m *Model) { send(m, agentsview.PromptSentMsg{Name: "keen"}) }},
		{"the message held for brisk is not sent yet",
			func(m *Model) {
				m.agents.Inner().Answer.Held.All = map[string]workspace.HeldMessage{"k": {ID: "1", Agent: "brisk", Text: "go on", State: workspace.HeldWaiting, At: time.Now()}}
			},
			func(m *Model) { m.agents.Inner().Answer.Held.All = nil }},
		{"a message is being typed into an agent",
			func(m *Model) { m.agents.Inner().Answer.Busy = true },
			func(m *Model) { m.agents.Inner().Answer.Busy = false }},
		{"an agent is being started",
			func(m *Model) { m.agents.Inner().StartingAgent = true },
			func(m *Model) { m.agents.Inner().StartingAgent = false }},
		{"first message after its close is not typed in yet",
			func(m *Model) { m.closing.phase = closeGreeting },
			func(m *Model) { m.closing = closeState{} }},
		{"your command deploy is still running",
			func(m *Model) { m.ownRunnerOf().claim("deploy\x00a") },
			func(m *Model) { m.ownRunnerOf().keys = nil }},
		{"Your message to alpha on studio is still on its way",
			func(m *Model) {
				m.remote.sending, m.remote.busy, m.remote.busyAct = &remoteDraft{who: alphaThere, name: "alpha", text: "go on"}, true, machines.ActReply
			},
			func(m *Model) { m.remote = remoteActState{} }},
		{"studio has not said yet whether the agent you asked for started",
			func(m *Model) { m.remote.machine, m.remote.busy, m.remote.busyAct = "studio", true, machines.ActStart },
			func(m *Model) { m.remote = remoteActState{} }},
		{"studio has not said yet whether alpha is closed",
			func(m *Model) {
				m.remote.machine, m.remote.name, m.remote.busy, m.remote.busyAct = "studio", "alpha", true, machines.ActClose
			},
			func(m *Model) { m.remote = remoteActState{} }},
	} {
		t.Run(c.what, func(t *testing.T) {
			e := newUpdateEnv(t, 80)
			e.tick()
			e.wait()
			c.owe(e.m)
			feed(e.m, e.key("y"))
			e.installed("0.2.0")
			e.hold(c.what)
			e.hold(c.what)
			assertFits(t, e.m.View(), 80, 40)
			c.end(e.m)
			if cmd := e.hold(""); !e.m.Reopen() || !isQuit(cmd) {
				t.Errorf("it did not reopen once that was through: %q", e.m.home.update.why)
			}
		})
	}
}

func TestAReopenThatWaitsEndsWithNOrAwayFromHome(t *testing.T) {
	waiting := func(t *testing.T) *updateEnv {
		t.Helper()
		e := newUpdateEnv(t, 80)
		e.tick()
		e.wait()
		e.m.agents.Inner().Answer.Busy = true
		feed(e.m, e.key("y"))
		e.hold("a message is being typed into an agent")
		return e
	}
	e := waiting(t)
	e.wait()
	e.key("n")
	e.shows("Arbor 0.2.0 runs the next time you open Arbor")
	e.m.agents.Inner().Answer.Busy = false
	if cmd := e.hold(""); cmd != nil || e.m.Reopen() {
		t.Error("n did not leave it")
	}

	e = waiting(t)
	e.key("esc")
	e.m.agents.Inner().Answer.Busy = false
	if cmd := e.hold(""); cmd != nil || e.m.Reopen() {
		t.Error("it reopened away from Home")
	}
	e.m.openOverlay(ovHome)
	e.shows("Arbor 0.2.0 is in place. y reopens Arbor with it")
}

func TestTheLookReadsTheSwitchFromTheFile(t *testing.T) {
	e := newUpdateEnv(t, 120)
	off := e.m.keys.Settings.Clone()
	off.UpdateLookOff = true
	if err := keys.SaveSettings(e.m.keys.SettingsPath, off); err != nil {
		t.Fatal(err)
	}
	e.tick()
	if n := len(e.r.Requests()); n != 0 {
		t.Errorf("%d requests after another window turned it off", n)
	}
	if e.m.keys.Settings.UpdateLook() {
		t.Error("this window still shows it on")
	}
	e.hides("is out")
}

func TestARestoreUnderWayHoldsTheReopen(t *testing.T) {
	m := oneScene(t, 120, 30).m
	stoppedAgent(t, m)
	m.persist()
	idle := func() string { m.autopilot.busy, m.leadKeep.busy = false, false; return m.owedNow() }
	if why := idle(); why != "" {
		t.Fatalf("held before the restore: %q", why)
	}
	screenOf(m)
	press(m, "R")
	screenOf(m)
	_, cmd := m.Update(keyMsg("y"))
	if why := m.owedNow(); why != "an agent is being started, restored or stopped" {
		t.Errorf("while the restore runs: %q", why)
	}
	runRestoreCmds(m, cmd)
	if why := idle(); why != "" {
		t.Errorf("after the restore: %q", why)
	}
}

func TestTheReopenLinesTakeAnswersInANarrowWindow(t *testing.T) {
	for _, width := range []int{50, 60, 76} {
		e := newUpdateEnv(t, width)
		e.tick()
		e.wait()
		e.m.agents.Inner().Answer.Busy = true
		feed(e.m, e.key("y"))
		e.wait()
		e.key("n")
		if !e.m.home.update.later {
			t.Errorf("width %d: n was not taken while it waits: %q", width, e.m.notice)
		}
		feed(e.m, e.m.updateCommand())
		e.m.agents.Inner().Answer.Busy = false
		e.wait()
		assertFits(t, e.m.View(), width, 40)
		if cmd := e.key("y"); !e.m.Reopen() || !isQuit(cmd) {
			t.Errorf("width %d: y did not reopen: %q", width, e.m.notice)
		}
		e = newUpdateEnv(t, width)
		e.src.Install.Kind = selfupdate.Other
		e.tick()
		e.wait()
		if e.key("n"); !e.m.home.update.found.Left {
			t.Errorf("width %d: n did not skip: %q", width, e.m.notice)
		}
	}
}
