package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func duringStart(t *testing.T) *Model {
	t.Helper()
	m := oneScene(t, 160, 30).m
	stoppedRecord(t, m, "keen", tree.RuntimeClaude)
	stoppedRecord(t, m, "brisk", tree.RuntimeCodex)
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin, d.CodexBin = "sh", "sh", "sh"
	m.agents.EnableDesk(d)
	m.agents.Inner().StartingAgent = true
	m.View()
	return m
}

func startEnds(m *Model, program string, err error) {
	msg := agentsview.AgentStartedMsg{Name: "young", Requested: "young", Program: program, ProjectID: m.project.ID, Pane: "%7", PID: 7, Err: err}
	m.Update(msg)
	m.View()
}

func TestRPressedWhileAnAgentStartsAsksOnceTheStartIsThrough(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Program, func(t *testing.T) {
			m := duringStart(t)
			press(m, "R")
			if m.tv.RestorePending() || !strings.Contains(m.notice, "R asks about the stopped agents as soon as the start") {
				t.Fatalf("R during a start: asked %v, notice %q", m.tv.RestorePending(), m.notice)
			}
			startEnds(m, k.Program, nil)
			if !m.tv.RestorePending() || !strings.Contains(oneScreenText(m), "Restore 2 agents? y/n") {
				t.Fatalf("the start is through and R never asked; notice %q\n%s", m.notice, oneScreenText(m))
			}
		})
	}
}

func TestTheQuestionOfAnRThatWaitedForAStartTakesTheNextKeyAtOnce(t *testing.T) {
	for _, between := range []string{"", "j"} {
		m := duringStart(t)
		clock := time.Now()
		m.one.now = func() time.Time { return clock }
		m.letterHold = true
		pressAt(m, "R")
		m.Update(burstFlushMsg{seq: m.burstGroup.seq})
		clock = clock.Add(time.Second)
		if between != "" {
			pressAt(m, between)
			clock = clock.Add(time.Second)
		}
		startEnds(m, tmuxdesk.ProgramCodex, nil)
		if !m.tv.RestorePending() {
			t.Fatalf("between %q: R never asked; notice %q", between, m.notice)
		}
		clock = clock.Add(100 * time.Millisecond)
		pressAt(m, "n")
		m.Update(burstFlushMsg{seq: m.burstGroup.seq})
		if held := m.tv.RestorePending(); held != (between != "") {
			t.Errorf("between %q: the question held the key: %v; notice %q", between, held, m.notice)
		}
	}
}

func TestRDuringAStartThatFailsKeepsWhyAndSaysToPressAgain(t *testing.T) {
	m := duringStart(t)
	press(m, "R")
	startEnds(m, tmuxdesk.ProgramCodex, errors.New("create window failed"))
	if m.tv.RestorePending() || m.tv.RestoreWaiting() {
		t.Fatal("R asked over the line that says why the start failed")
	}
	if !strings.Contains(m.notice, "create window failed") || !strings.Contains(m.notice, "R did nothing: press it again") {
		t.Errorf("notice %q", m.notice)
	}
	press(m, "R")
	if !m.tv.RestorePending() {
		t.Errorf("R after the failed start did not ask: %q", m.notice)
	}
}

func TestRDuringAStartNeverAsksOverWhatIsOpen(t *testing.T) {
	m := duringStart(t)
	press(m, "R")
	press(m, ":")
	if !m.line.open() {
		t.Fatalf(": during a start did not open the command line: %q", m.notice)
	}
	startEnds(m, tmuxdesk.ProgramClaude, nil)
	if m.tv.RestorePending() || !m.line.open() {
		t.Fatal("the question came up over the command line")
	}
	if !strings.Contains(m.notice, "Started young") || !strings.Contains(m.notice, "Press R again") {
		t.Errorf("notice %q", m.notice)
	}
}

func TestRDuringAStartAsksOnThePipelinePageItWasPressedOn(t *testing.T) {
	for _, then := range []string{"", "j", "d"} {
		m := pipeScene(t).m
		stoppedRecord(t, m, "keen", tree.RuntimeClaude)
		stoppedRecord(t, m, "brisk", tree.RuntimeCodex)
		d := tmuxdesk.New()
		d.TmuxBin, d.ClaudeBin, d.CodexBin = "sh", "sh", "sh"
		m.agents.EnableDesk(d)
		m.agents.Inner().StartingAgent = true
		diaChoose(t, m, "bg-one")
		press(m, "R")
		m.View()
		if !m.tv.RestoreWaitsForStart() || m.one.overlay != ovPipeline {
			t.Fatalf("R on the page during a start: overlay %q, notice %q", m.one.overlay.name(), m.notice)
		}
		if then != "" {
			press(m, then)
			m.View()
		}
		startEnds(m, tmuxdesk.ProgramCodex, nil)
		if m.one.overlay != ovPipeline {
			t.Errorf("then %q: the page closed", then)
		}
		if then == "d" {
			if m.tv.RestorePending() || !strings.Contains(m.notice, "Press R again") {
				t.Errorf("asked over the done list: %v, notice %q", m.tv.RestorePending(), m.notice)
			}
			continue
		}
		if !m.tv.RestorePending() || !strings.Contains(oneScreenText(m), "Restore 2 agents? y/n") {
			t.Fatalf("then %q: R never asked; notice %q\n%s", then, m.notice, oneScreenText(m))
		}
		m.one.now = func() time.Time { return time.Now().Add(time.Minute) }
		press(m, "n")
		if m.tv.RestorePending() || !strings.Contains(m.notice, "Not restored") {
			t.Errorf("then %q: n did not answer: %q", then, m.notice)
		}
	}
}

func TestEscDropsAnRThatWaitsForAStart(t *testing.T) {
	m := duringStart(t)
	press(m, "R")
	press(m, "esc")
	if !strings.Contains(m.notice, "R stopped waiting") {
		t.Errorf("notice %q", m.notice)
	}
	startEnds(m, tmuxdesk.ProgramClaude, nil)
	if m.tv.RestorePending() {
		t.Error("a dropped R asked anyway")
	}
}

func TestAKeyRefusedDuringAStartIsStillNamedOnceTheStartIsThrough(t *testing.T) {
	for _, end := range []error{nil, errors.New("create window failed")} {
		m := duringStart(t)
		for _, r := range m.agents.AgentRows() {
			if r.Name == "keen" {
				m.agents.Inner().CursorKey = r.Key
			}
		}
		press(m, "w")
		if !strings.Contains(m.notice, "An agent is still starting") {
			t.Fatalf("w on a stopped row during a start: %q", m.notice)
		}
		startEnds(m, tmuxdesk.ProgramCodex, end)
		if !strings.Contains(m.notice, "did nothing: press it again") {
			t.Errorf("the start's line (error %v) hid that w did nothing: %q", end, m.notice)
		}
	}
	m := duringStart(t)
	startEnds(m, tmuxdesk.ProgramCodex, nil)
	if strings.Contains(m.notice, "did nothing") {
		t.Errorf("no key was pressed: %q", m.notice)
	}
}

func TestAStartUnderWayIsNamedWhenClaudeCodeIsNotInstalled(t *testing.T) {
	m := duringStart(t)
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin, d.CodexBin = "sh", filepath.Join(t.TempDir(), "claude"), "sh"
	m.agents.EnableDesk(d)
	if why := m.agents.RestoreRefusal(); why != "An agent is still starting" {
		t.Errorf("with only Codex installed: %q", why)
	}
}
