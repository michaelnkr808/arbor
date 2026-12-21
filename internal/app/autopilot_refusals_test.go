package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAnOlderCodexLeadIsNeverTypedIntoByTheLeadActions(t *testing.T) {
	e := claudeAndCodexEnv(t, "cx")
	if rows := e.m.leadRows(); len(rows) != 1 || rows[0].Name != "cx" || rows[0].PID > 1 {
		t.Errorf("lead rows %v", rows)
	}
	e.m.agents.PointAgentsAt("codex:cx")
	command(e.m, "autopilot 8am")
	if e.m.autopilot.pending != nil || e.m.one.overlay == ovAutopilot {
		t.Errorf("autopilot opened on a Codex lead: %+v", e.m.autopilot.pending)
	}
	if !strings.Contains(e.m.notice, "was not started by Arbor") {
		t.Errorf("notice %q", e.m.notice)
	}
	for _, name := range []string{"send-keys", "load-buffer", "paste-buffer"} {
		if got := e.tmuxCallsNamed(t, name); len(got) != 0 {
			t.Errorf("%s reached a pane: %q", name, got)
		}
	}
}

func TestAutopilotWithTheCursorOnTheHeadingOfAProjectWithACodexLeadArborDidNotStartRefusesWithWhy(t *testing.T) {
	e := claudeAndCodexEnv(t, "cx")
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	command(e.m, "autopilot 8am")
	if e.m.autopilot.pending != nil || e.m.one.overlay == ovAutopilot {
		t.Fatalf("autopilot opened: %+v", e.m.autopilot.pending)
	}
	if !strings.Contains(e.m.notice, "cx") || !strings.Contains(e.m.notice, "was not started by Arbor") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestAutopilotWithTheCursorOnACodexRowDoesNotStartTheLead(t *testing.T) {
	e := claudeAndCodexEnv(t, "boss")
	e.m.agents.PointAgentsAt("codex:cx")
	command(e.m, "autopilot 8am")
	if e.m.autopilot.pending != nil || e.m.one.overlay == ovAutopilot {
		t.Fatalf("autopilot opened for %+v", e.m.autopilot.pending)
	}
	if !strings.Contains(e.m.notice, "cx") || !strings.Contains(e.m.notice, "was not started by Arbor") {
		t.Errorf("notice %q", e.m.notice)
	}
}

func TestAutopilotWithTheCursorOnAProjectsHeadingStillTakesAClaudeLead(t *testing.T) {
	e := claudeAndCodexEnv(t, "boss")
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	command(e.m, "autopilot 8am")
	if p := e.m.autopilot.pending; p == nil || p.Target.Session != "boss" || e.m.one.overlay != ovAutopilot {
		t.Fatalf("pending %+v notice %q", p, e.m.notice)
	}
}

func TestAutopilotOnAndOffNameTheAgent(t *testing.T) {
	m := sweepScene(t).m
	st := pendingRun(m)
	st.Target.Name = "boss"
	m.handleAutopilot(autopilotMsg{kind: autopilotStarted, st: st})
	if want := "Autopilot on for boss: Arbor types the brief into it as soon as it sits at its input line"; m.notice != want {
		t.Errorf("on: %q", m.notice)
	}
	stopping := st
	stopping.Phase, stopping.Briefed = autopilot.PhaseStopping, time.Now()
	m.handleAutopilot(autopilotMsg{kind: autopilotOffDone, st: stopping})
	if want := "Autopilot off for boss: Arbor types one wrap-up message into it"; m.notice != want {
		t.Errorf("stopping: %q", m.notice)
	}
	quiet := st
	quiet.Phase = autopilot.PhaseStopping
	m.handleAutopilot(autopilotMsg{kind: autopilotOffDone, st: quiet})
	if want := "Autopilot off for boss. If the brief was already going in, one wrap-up message follows"; m.notice != want {
		t.Errorf("quiet: %q", m.notice)
	}
}

var typingTmuxCalls = []string{"send-keys", "load-buffer", "paste-buffer", "new-session", "respawn-pane", "kill-pane", "kill-session"}

func noTypingReachedTmux(t *testing.T, e *deskEnv, what string) {
	t.Helper()
	for _, name := range typingTmuxCalls {
		if got := e.tmuxCallsNamed(t, name); len(got) != 0 {
			t.Errorf("%s: tmux %s was called: %q", what, name, got)
		}
	}
}

func TestAnOlderCodexLeadGetsNoNudgeNoCloseAndNoResume(t *testing.T) {
	e := claudeAndCodexEnv(t, "cx")
	e.m.leadKeep.live = true
	if cmd := e.m.leadKeepTick(); cmd != nil {
		msg, ok := cmd().(leadKeepMsg)
		if !ok || len(msg.typed) != 0 || len(msg.events) != 0 {
			t.Errorf("the stale-brief read of a Codex lead Arbor did not start: %+v", msg)
		}
		e.m.Update(msg)
	}
	e.m.agents.PointAgentsAt("codex:cx")
	command(e.m, "close")
	if want := "Not closed: cx: Arbor can't yet tell which Codex conversation is this agent's when the folder is shared"; e.m.notice != want {
		t.Errorf(":close notice %q", e.m.notice)
	}
	if e.m.one.overlay != ovNone || e.m.agents.Inner().Prompt.Question != "" {
		t.Errorf(":close asked something: overlay %v question %q", e.m.one.overlay, e.m.agents.Inner().Prompt.Question)
	}
	if len(e.m.closeKeys()) != 0 {
		t.Errorf("a close is under way: %v", e.m.closeKeys())
	}
	noTypingReachedTmux(t, e, "old Codex lead")
}

func TestTheNudgeReadStartsForAClaudeLead(t *testing.T) {
	e := claudeAndCodexEnv(t, "boss")
	e.m.leadKeep.live = true
	if cmd := e.m.leadKeepTick(); cmd == nil {
		t.Error("no stale-brief read for a Claude lead")
	}
}

func openCodeLeadEnv(t *testing.T, lead string) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	e.setSessions("oc")
	e.setPanes(openCodePaneLine("oc", e.a.Path))
	e.listing(fakeSession{ID: "ag000010", Name: "boss", Cwd: e.a.Path, State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-boss"})
	if lead != "" {
		if err := e.m.ws.SetProjectLead(e.a.ID, lead); err != nil {
			t.Fatal(err)
		}
	}
	e.poll(t)
	goView(e.m, common.ViewAgents)
	return e
}

func rowKeyNamed(t *testing.T, m *Model, name string) string {
	t.Helper()
	for _, r := range m.agents.AgentRows() {
		if r.Name == name {
			return r.Key
		}
	}
	t.Fatalf("no row %q", name)
	return ""
}

func unknownProgramEnv(t *testing.T, lead string) *pauseEnv {
	t.Helper()
	p := newPauseEnv(t)
	p.node("solo").AgentRuntime = "zzz"
	p.pauseOf(t, "solo")
	if lead != "" {
		if err := p.m.ws.SetProjectLead(p.a.ID, lead); err != nil {
			t.Fatal(err)
		}
		p.poll(t)
	}
	goView(p.m, common.ViewAgents)
	return p
}

func TestLeadAndAutopilotOnOpenCodeAndUnknownProgramRows(t *testing.T) {
	unknownReason := programs.ByID("zzz").Rule(programs.Drive).Reason
	if !programs.ByID(programs.IDOpenCode).Allows(programs.Drive) || unknownReason != "Arbor doesn't know this program, so it does nothing with it" {
		t.Fatalf("the table says OpenCode %+v and %q", programs.ByID(programs.IDOpenCode).Rule(programs.Drive), unknownReason)
	}
	type scene struct {
		m      *Model
		leadOf func() string
		cursor func()
		head   func()
	}
	build := map[string]func(t *testing.T, lead string) scene{
		"opencode": func(t *testing.T, lead string) scene {
			e := openCodeLeadEnv(t, lead)
			return scene{e.m, func() string { return leadOf(e) }, func() { e.m.agents.PointAgentsAt("opencode:oc") }, func() { e.m.agents.PointAgentsAt("head:" + e.a.ID) }}
		},
		"unknown": func(t *testing.T, lead string) scene {
			p := unknownProgramEnv(t, lead)
			return scene{p.m, func() string { pr, _, _ := p.m.ws.ProjectByID(p.a.ID); return pr.Lead }, func() { p.m.agents.PointAgentsAt(rowKeyNamed(t, p.m, "solo")) }, func() { p.m.agents.PointAgentsAt("head:" + p.a.ID) }}
		},
	}
	for name, reason := range map[string]string{"opencode": "it " + processUnknownWhy, "unknown": unknownReason} {
		sc := build[name](t, "")
		sc.cursor()
		before := sc.leadOf()
		command(sc.m, "lead")
		if name == "opencode" {
			if got := sc.leadOf(); got != "oc" || !strings.Contains(sc.m.notice, "oc is now the lead") {
				t.Errorf("opencode :lead: lead %q, notice %q", got, sc.m.notice)
			}
		} else {
			if sc.m.notice != reason {
				t.Errorf("%s :lead: notice %q, want %q", name, sc.m.notice, reason)
			}
			if got := sc.leadOf(); got != before {
				t.Errorf("%s :lead changed the lead from %q to %q", name, before, got)
			}
		}

		sc = build[name](t, "")
		sc.cursor()
		command(sc.m, "autopilot 8am")
		if sc.m.autopilot.pending != nil || sc.m.one.overlay == ovAutopilot {
			t.Errorf("%s: autopilot opened for %+v", name, sc.m.autopilot.pending)
		}
		if !strings.HasPrefix(sc.m.notice, "Autopilot can't act on ") || !strings.HasSuffix(sc.m.notice, ": "+reason) {
			t.Errorf("%s cursor row: notice %q", name, sc.m.notice)
		}
	}
	oc := openCodeLeadEnv(t, "oc")
	oc.m.agents.PointAgentsAt("head:" + oc.a.ID)
	command(oc.m, "autopilot 8am")
	if oc.m.autopilot.pending != nil || oc.m.one.overlay == ovAutopilot || oc.m.notice != "Select a running agent: the project's lead \"oc\" "+processUnknownWhy {
		t.Errorf("opencode lead: pending %+v notice %q", oc.m.autopilot.pending, oc.m.notice)
	}
	un := unknownProgramEnv(t, "solo")
	un.m.agents.PointAgentsAt("head:" + un.a.ID)
	command(un.m, "autopilot 8am")
	if un.m.autopilot.pending != nil || un.m.one.overlay == ovAutopilot || un.m.notice != "Autopilot can't act on the project's lead \"solo\": "+unknownReason {
		t.Errorf("unknown lead: pending %+v notice %q", un.m.autopilot.pending, un.m.notice)
	}
	noTypingReachedTmux(t, oc, "opencode lead")
}

func settledLine(m *Model, st autopilot.State) string {
	m.handleAutopilot(autopilotMsg{kind: autopilotStarted, st: st})
	m.handleAutopilot(autopilotMsg{kind: autopilotRound, rep: autopilot.Report{State: st, Notes: []string{"Autopilot on for " + st.Target.Name + ": it has its brief"}}})
	return m.notice
}

func TestTheLineThatStaysNamesTheAgentAutopilotActsOn(t *testing.T) {
	e := claudeAndCodexEnv(t, "boss")
	e.m.agents.PointAgentsAt("head:" + e.a.ID)
	command(e.m, "autopilot 8am")
	p := e.m.autopilot.pending
	if p == nil || p.Target.Name != "boss" {
		t.Fatalf("pending %+v notice %q", p, e.m.notice)
	}
	if got, want := settledLine(e.m, *p), "Autopilot on for boss: it has its brief"; got != want {
		t.Errorf("lead from a heading: %q, want %q", got, want)
	}

	e2 := claudeAndCodexEnv(t, "")
	selectAgent(t, e2.m, "boss")
	command(e2.m, "autopilot 8am")
	p2 := e2.m.autopilot.pending
	if p2 == nil || p2.Target.Name != "boss" {
		t.Fatalf("selected agent: pending %+v notice %q", p2, e2.m.notice)
	}
	if got, want := settledLine(e2.m, *p2), "Autopilot on for boss: it has its brief"; got != want {
		t.Errorf("selected agent: %q, want %q", got, want)
	}
	off := autopilot.State{Target: p2.Target, Phase: autopilot.PhaseStopping}
	e2.m.handleAutopilot(autopilotMsg{kind: autopilotOffDone, st: off})
	e2.m.handleAutopilot(autopilotMsg{kind: autopilotRound, rep: autopilot.Report{State: off}})
	if want := "Autopilot off for boss. If the brief was already going in, one wrap-up message follows"; e2.m.notice != want {
		t.Errorf("off after a quiet round: %q, want %q", e2.m.notice, want)
	}
}

func TestASavedLeadOfAnUnknownProgramCanAlwaysBeTakenOff(t *testing.T) {
	p := newPauseEnv(t)
	p.node("solo").AgentRuntime = "zzz"
	p.node("spec").AgentRuntime = "zzz"
	p.pauseOf(t, "solo", "spec")
	if err := p.m.ws.SetProjectLead(p.a.ID, "solo"); err != nil {
		t.Fatal(err)
	}
	p.poll(t)
	goView(p.m, common.ViewAgents)
	reason := programs.ByID("zzz").Rule(programs.Drive).Reason

	p.m.agents.PointAgentsAt(rowKeyNamed(t, p.m, "spec"))
	command(p.m, "lead")
	if p.m.notice != reason {
		t.Errorf("another unknown row: notice %q, want %q", p.m.notice, reason)
	}
	if pr, _, _ := p.m.ws.ProjectByID(p.a.ID); pr.Lead != "solo" {
		t.Errorf("the lead became %q", pr.Lead)
	}

	p.m.agents.PointAgentsAt(rowKeyNamed(t, p.m, "solo"))
	command(p.m, "lead")
	press(p.m, "y")
	if pr, _, _ := p.m.ws.ProjectByID(p.a.ID); pr.Lead != "" {
		t.Errorf("the lead is still %q; notice %q", pr.Lead, p.m.notice)
	}
}
