package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// :close on a Codex agent Arbor started in a worktree of its own, whose
// conversation Arbor learned from Codex's files: Arbor's wrap-up typed
// through the checked path, the wait read from Codex's file of that
// conversation, the stop :restart makes and a new Codex conversation with the
// same name and choices. The fake tmux and stand-in starts: no real Codex
// runs.

// codexCloseEnv is a Codex agent of its own worktree with a known
// conversation, a sender and a start that record what they were asked.
type codexCloseEnv struct {
	*deskEnv
	name, wt, id, file string
	send               *fakeSend
	stops              int
	starts             []string
	fresh              agentsview.CodexFresh
	startErr           error
	timers             []tea.Msg
	report, reportKey  string
	greetings          []string
	realBackground     func()
}

const (
	codexNewPane   = "%2"
	codexNewPID    = 71001
	codexNewThread = "01a23142-ef80-7abc-8def-0123456789ab"
)

// newThread writes Codex's file of a new conversation of the agent's
// worktree, as Codex does after its first message, and returns its id.
func (c *codexCloseEnv) newThread(t *testing.T, id string) {
	t.Helper()
	line := `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"` + c.wt + `","originator":"codex-tui","source":"cli","timestamp":"2026-12-01T11:00:00.000Z"}}` + "\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(c.file), "rollout-2026-12-01T11-00-00-"+id+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

// closesThrough runs a close of the agent up to its new conversation.
func (c *codexCloseEnv) closesThrough(t *testing.T) {
	t.Helper()
	c.ask(t)
	c.says(t, "user", closeWrapUpCodex(false, ""))
	c.show(t, workingScreen)
	c.says(t, "assistant", "Memory: NOTES.md\nGit: abc1234 Wrap up\nOpen loops: none")
	c.show(t, finishedScreen)
	c.show(t, finishedScreen)
	if len(c.starts) != 1 || c.m.closing.phase != closeNone {
		t.Fatalf("starts %v, phase %v, notice %q", c.starts, c.m.closing.phase, c.m.notice)
	}
	c.setPanes(codexPaneLineIn(c.name, codexNewPane, c.wt))
}

func newCodexCloseEnv(t *testing.T) *codexCloseEnv {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	e := newDeskEnv(t)
	canStart(e.m)
	name := "wt-cx"
	wt := filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	e.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: tree.RuntimeCodex, Program: tmuxdesk.ProgramCodex, ProjectID: e.a.ID,
		Model: "gpt-x", Effort: "high", Skip: true,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 71000, Start: listedStart, Server: name}})
	e.m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(codexPaneLineIn(name, "%1", wt))
	setCapture(t, idleScreen)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	c := &codexCloseEnv{deskEnv: e, name: name, wt: wt, send: &fakeSend{}}
	c.id = codexThreadIn(t, wt)
	matches, _ := filepath.Glob(filepath.Join(os.Getenv("CODEX_HOME"), "sessions", "*", "*", "*", "rollout-*"+c.id+".jsonl"))
	if len(matches) != 1 {
		t.Fatalf("the conversation's file: %v", matches)
	}
	c.file = matches[0]
	e.poll(t)
	if n := c.node(t); n.ResumeID != c.id || n.AgentModel != "gpt-x" || n.AgentEffort != "high" || !n.SkipPermissions {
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
		for _, r := range m.closeRuns() {
			if r.key == key {
				node = r.node
			}
		}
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
			c.greetings = append(c.greetings, greeting)
			s := "no-skip"
			if skip {
				s = "skip"
			}
			c.starts = append(c.starts, dir+" "+name+" "+s+" "+old)
			if c.fresh.Report.Name != "" {
				if err := c.m.ws.OpenTurnReport(c.fresh.Report.Name, c.reportKey); err != nil {
					t.Error(err)
				}
			}
			return c.fresh, c.startErr
		}
	}
	closeTimer = func(_ time.Duration, msg tea.Msg) tea.Cmd { c.timers = append(c.timers, msg); return nil }
	t.Cleanup(func() { closeStop, closeStartCodex, closeTimer = wasStop, wasStart, wasTimer })
	return c
}

func (c *codexCloseEnv) node(t *testing.T) *tree.Node {
	t.Helper()
	n := agentNamed(c.m.tree, c.name)
	if n == nil {
		t.Fatalf("no record of %s", c.name)
	}
	return n
}

// says appends a message to the agent's conversation, as Codex writes it:
// the message itself and Codex's own event of it.
func (c *codexCloseEnv) says(t *testing.T, role, text string) {
	t.Helper()
	kind, event := "output_text", "agent_message"
	if role == "user" {
		kind, event = "input_text", "user_message"
	}
	item, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": role,
		"content": []map[string]string{{"type": kind, "text": text}}}})
	ev, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]any{"type": event, "message": text}})
	f, err := os.OpenFile(c.file, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(append(append(item, '\n'), ev...), '\n')); err != nil {
		t.Fatal(err)
	}
}

// show puts this screen in the agent's pane, polls, and runs the close's
// look after the poll.
func (c *codexCloseEnv) show(t *testing.T, screen string) {
	t.Helper()
	setCapture(t, screen)
	c.poll(t)
	for _, r := range c.m.closeRuns() {
		r.busy = false
	}
	closeStep(c.m, c.m.closeAfterPoll())
}

// ask runs :close on the agent and y, and checks that Arbor's wrap-up for
// Codex was typed into its pane.
func (c *codexCloseEnv) ask(t *testing.T) {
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
	sent := c.send.all()
	if len(sent) != 1 || sent[0].text != closeWrapUpCodex(false, "") || sent[0].pane != "%1" {
		t.Fatalf("typed %v", sent)
	}
}

// A Codex agent closes the way a Claude agent does, ending in a new Codex
// conversation with the same name, folder, model, effort and permission
// choice; its old conversation is kept among its earlier ones and the report
// of its new start is on its record.
func TestCloseACodexAgentStartsANewCodexConversation(t *testing.T) {
	c := newCodexCloseEnv(t)
	m := c.m
	c.ask(t)
	c.show(t, idleScreen)
	if c.stops != 0 || m.closing.phase != closeWaiting {
		t.Fatalf("stopped before the wrap-up ran: %d %v %q", c.stops, m.closing.phase, m.notice)
	}
	c.says(t, "user", closeWrapUpCodex(false, ""))
	c.show(t, workingScreen)
	c.says(t, "assistant", "Memory: NOTES.md\nGit: abc1234 Wrap up\nOpen loops: none")
	c.show(t, finishedScreen)
	if c.stops != 1 {
		t.Fatalf("stops %d, phase %v, notice %q", c.stops, m.closing.phase, m.notice)
	}
	c.show(t, finishedScreen)
	if len(c.starts) != 1 || c.starts[0] != c.wt+" "+c.name+" skip " {
		t.Fatalf("starts %v, phase %v, notice %q", c.starts, m.closing.phase, m.notice)
	}
	n := c.node(t)
	if n.ResumeID != "" || len(n.PrevResumeIDs) != 1 || n.PrevResumeIDs[0] != c.id || n.ResumeReported {
		t.Errorf("conversations: now %q, earlier %v, reported %v", n.ResumeID, n.PrevResumeIDs, n.ResumeReported)
	}
	if n.ReportAs != c.report || !n.ReportOwn {
		t.Errorf("report %q own %v", n.ReportAs, n.ReportOwn)
	}
	if n.AgentRuntime != tree.RuntimeCodex || n.AgentModel != "gpt-x" || n.AgentEffort != "high" || !n.SkipPermissions || n.WorktreePath != c.wt {
		t.Errorf("choices: %+v", n)
	}
	if n.Process.TmuxSession != c.name || n.Process.TmuxPane != codexNewPane || n.Process.TmuxPID != codexNewPID || n.Paused || n.StoppedByRestart {
		t.Errorf("process: %+v paused %v stopped %v", n.Process, n.Paused, n.StoppedByRestart)
	}
	if m.closing.phase != closeNone || m.notice != "Closed "+c.name+": it starts again as a new conversation" {
		t.Errorf("after: %v %q", m.closing.phase, m.notice)
	}
	if m.ws.ClosingAgent(c.name, "", time.Now()) {
		t.Error("the claim outlived the close")
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "new Codex conversation") || !strings.Contains(string(data), c.id) {
		t.Errorf("log:\n%s", data)
	}
}

// A last message that asks a question is no wrap-up: the close waits.
func TestCloseACodexAgentWaitsOnAQuestion(t *testing.T) {
	c := newCodexCloseEnv(t)
	m := c.m
	c.ask(t)
	c.says(t, "user", closeWrapUpCodex(false, ""))
	c.show(t, workingScreen)
	c.says(t, "assistant", "You are on main. Should I commit there, or make a branch first?")
	c.show(t, finishedScreen)
	c.show(t, finishedScreen)
	if c.stops != 0 || len(c.starts) != 0 || m.closing.phase != closeWaiting {
		t.Fatalf("a question: stops %d starts %v phase %v notice %q", c.stops, c.starts, m.closing.phase, m.notice)
	}
}

// A Codex agent whose conversation Arbor does not know is refused, and
// nothing is typed.
func TestCloseACodexAgentWithoutAKnownConversationIsRefused(t *testing.T) {
	e, name, _ := codexInWorktree(t)
	m := e.m
	send := &fakeSend{}
	m.leadSendFn = send.send
	selectAgent(t, m, name)
	colon(m, "close")
	if m.closing.phase != closeNone || !strings.HasPrefix(m.notice, "Not closed: "+name+": ") || len(send.all()) != 0 {
		t.Fatalf("phase %v notice %q typed %v", m.closing.phase, m.notice, send.all())
	}
}

// Its conversation known but Codex's file of it gone: refused, as Arbor
// could not tell when the wrap-up is done nor start it again where it was.
func TestCloseACodexAgentWhoseConversationFileIsGoneIsRefused(t *testing.T) {
	c := newCodexCloseEnv(t)
	if err := os.Remove(c.file); err != nil {
		t.Fatal(err)
	}
	selectAgent(t, c.m, c.name)
	colon(c.m, "close")
	if c.m.closing.phase != closeNone || !strings.HasPrefix(c.m.notice, "Not closed: "+c.name+": ") || !strings.Contains(c.m.notice, c.id) || len(c.send.all()) != 0 {
		t.Fatalf("phase %v notice %q typed %v", c.m.closing.phase, c.m.notice, c.send.all())
	}
}

// Arbor's wrap-up for Codex fits what Codex shows as typed in its box, with
// the brief's path of a lead too, and asks for the same labelled last lines.
func TestCloseWrapUpForCodexFitsItsBox(t *testing.T) {
	long := "/Users/someone/Library/Application Support/arbor/projects/a-project-with-a-long-name-123456/brief.md"
	for _, text := range []string{closeWrapUpCodex(false, ""), closeWrapUpCodex(true, ""), closeWrapUpCodex(true, long)} {
		if n := len([]rune(text)); n > closeCodexWrapUpMax {
			t.Errorf("%d characters: %q", n, text)
		}
		if strings.Contains(text, "\n") || !strings.HasPrefix(text, closeWrapUpOpening) {
			t.Errorf("not one line opening as Arbor's wrap-up: %q", text)
		}
		for _, e := range closeWrapUpEnding {
			if !strings.Contains(text, "\""+e.label+"\"") {
				t.Errorf("no %q in %q", e.label, text)
			}
		}
	}
	if !strings.Contains(closeWrapUpCodex(true, long), long) {
		t.Error("a lead's wrap-up does not name its brief")
	}
}

// Lines of Codex's file: its messages are read, its own events and settings
// are no turn of the conversation.
func TestCloseReadsCodexLines(t *testing.T) {
	item := func(role, kind, text string) []byte {
		b, _ := json.Marshal(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": role,
			"content": []map[string]string{{"type": kind, "text": text}}}})
		return b
	}
	if text, ok := assistantText(item("assistant", "output_text", "Memory: x")); !ok || text != "Memory: x" {
		t.Errorf("assistant message: %q %v", text, ok)
	}
	if _, ok := assistantText(item("user", "input_text", "hello")); ok {
		t.Error("a user message read as the agent's")
	}
	if !closeCommandLine(item("user", "input_text", closeWrapUpCodex(false, ""))) {
		t.Error("the typed wrap-up not seen")
	}
	if closeCommandLine(item("assistant", "output_text", closeWrapUpOpening)) {
		t.Error("the agent quoting the wrap-up read as it typed")
	}
	if !closeTurnLine(item("assistant", "output_text", "done")) {
		t.Error("a message is no turn")
	}
	for _, line := range []string{
		`{"type":"event_msg","payload":{"type":"agent_message","message":"done"}}`,
		`{"type":"turn_context","payload":{"cwd":"/x"}}`,
	} {
		if closeTurnLine([]byte(line)) {
			t.Errorf("a turn: %s", line)
		}
	}
}

// The new conversation is the agent's once Codex reports it, the way any
// Codex start learns its conversation; the old one is never taken for it.
func TestCloseACodexAgentLearnsItsNewConversationFromItsReport(t *testing.T) {
	c := newCodexCloseEnv(t)
	c.closesThrough(t)
	c.show(t, idleScreen)
	if n := c.node(t); n.ResumeID != "" || n.ReportAs != c.report {
		t.Fatalf("before the new conversation's first turn: conversation %q report %q", n.ResumeID, n.ReportAs)
	}
	c.newThread(t, codexNewThread)
	if err := c.m.ws.SaveTurnReport(c.report, c.reportKey, codexNewThread, time.Now()); err != nil {
		t.Fatal(err)
	}
	c.show(t, idleScreen)
	if n := c.node(t); n.ResumeID != codexNewThread || !n.ResumeReported {
		t.Errorf("conversation %q reported %v", n.ResumeID, n.ResumeReported)
	}
}

// A start that gave the agent no report of Arbor's (the person's own notify
// in Codex's settings) learns the new conversation from Codex's files in its
// worktree, never the one :close ended.
func TestCloseACodexAgentWithoutAReportLearnsOnlyItsNewConversation(t *testing.T) {
	c := newCodexCloseEnv(t)
	c.fresh.Report = tmuxdesk.Report{Own: true}
	c.closesThrough(t)
	c.show(t, idleScreen)
	c.show(t, idleScreen)
	if n := c.node(t); n.ResumeID != "" || n.ReportAs != "" {
		t.Fatalf("learned the old conversation again: %q (report %q)", n.ResumeID, n.ReportAs)
	}
	c.newThread(t, codexNewThread)
	c.show(t, idleScreen)
	if n := c.node(t); n.ResumeID != codexNewThread {
		t.Errorf("conversation %q, want the new one", n.ResumeID)
	}
}

// A project's lead that runs Codex (only an older Arbor made one) is closed
// with a lead's wrap-up, and its new conversation's first message is the
// lead's, as for a Claude lead: read the brief, the decisions log, and where
// its old conversation is.
func TestCloseACodexLeadGetsItsFirstMessage(t *testing.T) {
	c := newCodexCloseEnv(t)
	m := c.m
	if err := m.ws.SetProjectLead(c.a.ID, c.name); err != nil {
		t.Fatal(err)
	}
	c.poll(t)
	selectAgent(t, m, c.name)
	colon(m, "close")
	closeStep(m, pressCmd(m, "y"))
	sent := c.send.all()
	if m.closing.phase != closeWaiting || len(sent) != 1 || !strings.Contains(sent[0].text, "You are the project's lead") {
		t.Fatalf("phase %v typed %v notice %q", m.closing.phase, sent, m.notice)
	}
	brief := m.closing.briefPath
	c.says(t, "user", sent[0].text)
	c.show(t, workingScreen)
	c.says(t, "assistant", "Memory: brief updated\nGit: nothing to commit\nOpen loops: none")
	c.show(t, finishedScreen)
	c.show(t, finishedScreen)
	if len(c.starts) != 1 || m.closing.phase != closeNone || len(c.send.all()) != 1 {
		t.Fatalf("starts %v phase %v typed %v notice %q", c.starts, m.closing.phase, c.send.all(), m.notice)
	}
	if want := CloseFirstText(brief, newestDecisionsLog(c.wt), c.file); len(c.greetings) != 1 || c.greetings[0] != want {
		t.Errorf("first message %q, want %q", c.greetings, want)
	}
	if m.notice != "Closed "+c.name+": it starts again from its brief" {
		t.Errorf("notice %q", m.notice)
	}
}

// A plain Codex agent's new conversation gets no first message of :close's.
func TestCloseACodexAgentTypesNoFirstMessage(t *testing.T) {
	c := newCodexCloseEnv(t)
	c.closesThrough(t)
	if len(c.greetings) != 1 || c.greetings[0] != "" {
		t.Errorf("first message %q", c.greetings)
	}
}

// :close on the project's heading closes its Codex agent too.
func TestCloseOnAHeadingClosesACodexAgent(t *testing.T) {
	c := newCodexCloseEnv(t)
	m := c.m
	m.agents.PointAgentsAt("head:" + c.a.ID)
	colon(m, "close")
	if m.one.overlay != ovCloseAll || m.closeAll == nil || !strings.Contains(m.closeAllText(100, 40), c.name) {
		t.Fatalf("no pane with %s; notice %q", c.name, m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	if sent := c.send.all(); len(sent) != 1 || sent[0].text != closeWrapUpCodex(false, "") {
		t.Fatalf("typed %v; notice %q", sent, m.notice)
	}
	c.says(t, "user", closeWrapUpCodex(false, ""))
	c.show(t, workingScreen)
	c.says(t, "assistant", "Memory: NOTES.md\nGit: abc1234 Wrap up\nOpen loops: none")
	c.show(t, finishedScreen)
	c.show(t, finishedScreen)
	if c.stops != 1 || len(c.starts) != 1 {
		t.Fatalf("stops %d starts %v; notice %q", c.stops, c.starts, m.notice)
	}
	c.setPanes(codexPaneLineIn(c.name, codexNewPane, c.wt))
	c.show(t, idleScreen)
	if m.closeAll != nil || !strings.HasPrefix(m.notice, "Closed 1 of 1 agents of") {
		t.Fatalf("after: batch %v notice %q", m.closeAll != nil, m.notice)
	}
}

// Codex's box, as a styled capture shows it: the dim placeholder of an empty
// box, or text typed in it.
func codexBox(text string, typed bool) string {
	line := "› \x1b[2mAsk Codex to do anything\x1b[0m"
	if typed {
		line = "› " + text
	}
	return strings.Replace(idleScreen, "› Ask Codex to do anything", line, 1)
}

var codexTestTarget = autopilot.Target{Name: "wt-cx", Session: "lead", Pane: "%7", PanePID: 100}

// codexDesk is autopilotDesk with a Codex in the pane, its pane's process
// pid.
func codexDesk(t *testing.T, pid string, screens ...string) (*tmuxdesk.Desk, string) {
	t.Helper()
	d, log := autopilotDesk(t, screens...)
	k := programs.ByID(programs.IDCodex)
	t.Setenv("FAKE_TMUX_PANEINFO", "lead\t"+k.Process()+"\t100\t/usr/bin/env "+k.Program)
	t.Setenv("FAKE_TMUX_OWN", pid)
	d.ReadJob = func(context.Context, int) (tmuxdesk.Job, error) { return tmuxdesk.Job{PGID: 100, TPGID: 100}, nil }
	return d, log
}

// Arbor's wrap-up goes into Codex as one checked paste, Enter only once the
// box shows it; text typed in the box, a busy screen, another process in the
// pane or a wrap-up too long for Codex's box types nothing.
func TestCloseTypesIntoCodexThroughACheckedPaste(t *testing.T) {
	text := closeWrapUpCodex(false, "")
	d, log := codexDesk(t, "100", codexBox("", false), codexBox("", false), codexBox(text, true))
	if err := newAutopilotSender(d).SendCodex(context.Background(), codexTestTarget, text); err != nil {
		t.Fatal(err)
	}
	got := autopilotTyped(t, log)
	if len(got) != 2 || !strings.Contains(got[0], "paste-buffer -p") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("typed %q, want one bracketed paste and then Enter", got)
	}
	for name, tc := range map[string]struct{ pid, screen, text string }{
		"text in the box":       {"100", codexBox("let me think", true), text},
		"working":               {"100", workingScreen, text},
		"another process":       {"555", codexBox("", false), text},
		"longer than Codex box": {"100", codexBox("", false), strings.Repeat("x", closeCodexWrapUpMax+1)},
	} {
		d, log := codexDesk(t, tc.pid, tc.screen)
		if err := newAutopilotSender(d).SendCodex(context.Background(), codexTestTarget, tc.text); err == nil {
			t.Errorf("%s: typed", name)
		}
		if got := autopilotTyped(t, log); len(got) != 0 {
			t.Errorf("%s: typed %q", name, got)
		}
	}
}

func codexMaybeMarks(t *testing.T, c *codexCloseEnv) int {
	t.Helper()
	all, err := c.m.ws.CloseJournal()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range all {
		if e.MaybeSent {
			n++
		}
	}
	return n
}

// A wrap-up that may have been typed into a Codex agent asks before anything
// is typed again; y forgets the note only when Codex sits idle at an empty
// box, and a box with text in it keeps the note.
func TestAStuckCodexWrapUpAsksAndYForgets(t *testing.T) {
	for name, tc := range map[string]struct {
		screen string
		forgot bool
	}{
		"empty box":       {codexBox("", false), true},
		"text in the box": {codexBox("half a thought", true), false},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCodexCloseEnv(t)
			m := c.m
			c.send.fail = autopilot.ErrMaybeSent
			selectAgent(t, m, c.name)
			colon(m, "close")
			closeStep(m, pressCmd(m, "y"))
			c.send.fail = nil
			if !strings.Contains(m.notice, "may have been typed") || codexMaybeMarks(t, c) != 1 {
				t.Fatalf("no may-have-been-typed mark: %q", m.notice)
			}
			colon(m, "close "+c.name)
			if m.closing.phase != closeConfirm || !m.closing.forget || !strings.Contains(m.closePrompt(), "y: it was not sent, so forget that") {
				t.Fatalf("phase %v forget %v prompt %q notice %q", m.closing.phase, m.closing.forget, m.closePrompt(), m.notice)
			}
			d, log := codexDesk(t, "100", tc.screen)
			was := closeCodexReadyLook
			closeCodexReadyLook = func(*Model) func(context.Context, autopilot.Target) error { return newAutopilotSender(d).readyCodex }
			t.Cleanup(func() { closeCodexReadyLook = was })
			m.closing.target = codexTestTarget
			forgotStep(m, pressCmd(m, "y"))
			marks := codexMaybeMarks(t, c)
			if tc.forgot && (marks != 0 || m.notice != c.name+": forgot that Arbor's wrap-up may have been sent. :close it again to close it") ||
				!tc.forgot && (marks != 1 || !strings.HasPrefix(m.notice, "Not forgotten: "+c.name+": ")) {
				t.Fatalf("marks %d notice %q", marks, m.notice)
			}
			if got := autopilotTyped(t, log); len(got) != 0 || len(c.send.all()) != 0 {
				t.Errorf("typed %q %v", got, c.send.all())
			}
		})
	}
}

// A close of a Codex agent cut short by a quit after its summary is told at
// the next start and picked up from Codex's file of the conversation, with no
// second wrap-up.
func TestACutCodexCloseIsPickedUpFromCodexsFile(t *testing.T) {
	c := newCodexCloseEnv(t)
	m := c.m
	c.ask(t)
	c.says(t, "user", closeWrapUpCodex(false, ""))
	c.show(t, workingScreen)
	feed(m, m.closeQuit())
	if m.closing.phase != closeNone {
		t.Fatalf("the quit left the close under way: %v", m.closing.phase)
	}
	m.claimKeeper = nil
	c.says(t, "assistant", "Memory: NOTES.md\nGit: abc1234 Wrap up\nOpen loops: none")

	was := closeCutEvery
	closeCutEvery = 0
	t.Cleanup(func() { closeCutEvery = was })
	setCapture(t, finishedScreen)
	c.poll(t)
	m.startNotice = ""
	for _, next := range feed(m, m.closeCutLook()) {
		messages(next)
	}
	if want := "The close of " + c.name + " was cut short when Arbor quit: Arbor's wrap-up finished. :close " + c.name + " picks it up"; !strings.Contains(m.startNotice, want) {
		t.Fatalf("start notice %q, want %q", m.startNotice, want)
	}
	colon(m, "close "+c.name)
	if m.closing.phase != closeConfirm || !strings.Contains(m.closePrompt(), "without typing") {
		t.Fatalf("no pick-up question: phase %v prompt %q notice %q", m.closing.phase, m.closePrompt(), m.notice)
	}
	closeStep(m, pressCmd(m, "y"))
	if len(c.send.all()) != 1 || c.stops != 1 || len(c.starts) != 1 {
		t.Fatalf("typed %d, stops %d, starts %v, notice %q", len(c.send.all()), c.stops, c.starts, m.notice)
	}
}

// codexWide is Codex's screen in a pane of width columns and 24 rows with
// text in its box, wrapped the way Codex wraps it ("› " on the first row,
// two spaces before the others); a box taller than the pane loses its top
// rows.
func codexWide(text string, width int) string {
	per := width - 2
	var box []string
	r := []rune(text)
	for i := 0; i < len(r); i += per {
		lead := "  "
		if i == 0 {
			lead = "› "
		}
		box = append(box, lead+string(r[i:min(len(r), i+per)]))
	}
	rows := append([]string{"• done", ""}, box...)
	rows = append(rows, "", "  GPT-6-Luna low · /work/repo", "  ? for shortcuts")
	return strings.Join(rows[max(0, len(rows)-24):], "\n") + "\n"
}

// Arbor's wrap-up into Codex in an 80-column pane, Arbor's default: the box
// grows to a dozen rows and Enter is pressed once it shows the wrap-up. In a
// pane too narrow for the box, Enter is never pressed, and :close says the
// wrap-up was pasted but not seen, not that tmux failed.
func TestCloseWrapUpIntoCodexAtEightyColumns(t *testing.T) {
	text := closeWrapUpCodex(false, "")
	d, log := codexDesk(t, "100", codexBox("", false), codexBox("", false), codexWide(text, 80))
	if err := newAutopilotSender(d).SendCodex(context.Background(), codexTestTarget, text); err != nil {
		t.Fatalf("80 columns: %v", err)
	}
	if got := autopilotTyped(t, log); len(got) != 2 || !strings.Contains(got[0], "paste-buffer -p") || got[1] != "send-keys -t %7 Enter" {
		t.Errorf("80 columns: typed %q", got)
	}

	narrow := codexWide(text, 40)
	if strings.Contains(narrow, "›") {
		t.Fatalf("the wrap-up fits a 40-column pane:\n%s", narrow)
	}
	d, log = codexDesk(t, "100", codexBox("", false), codexBox("", false), narrow)
	err := newAutopilotSender(d).SendCodex(context.Background(), codexTestTarget, text)
	if !errors.Is(err, autopilot.ErrMaybeSent) || !closePastedUnseen(err) {
		t.Fatalf("40 columns: err = %v", err)
	}
	for _, c := range autopilotTyped(t, log) {
		if strings.HasSuffix(c, "Enter") {
			t.Errorf("40 columns: Enter was pressed: %q", c)
		}
	}
	t.Setenv("FAKE_TMUX_CAPDIR", "")
	t.Setenv("FAKE_TMUX_OWN", "")
	c := newCodexCloseEnv(t)
	c.send.fail = err
	selectAgent(t, c.m, c.name)
	colon(c.m, "close")
	closeStep(c.m, pressCmd(c.m, "y"))
	want := "Not closed: Arbor's wrap-up was pasted into " + c.name + "'s input box, but Arbor could not see it there, so it did not press Enter."
	if !strings.HasPrefix(c.m.notice, want) || strings.Contains(c.m.notice, "tmux failed") {
		t.Errorf("notice %q", c.m.notice)
	}
}

// After a close whose new start gave no report, the new conversation is
// learned in the same worktree and tmux session as the one the close ended:
// the ended one is no second candidate, so a start again, w, R and a second
// :close (RowConversation, before each) still know the agent's conversation.
func TestCloseACodexAgentTwiceWithoutAReport(t *testing.T) {
	c := newCodexCloseEnv(t)
	c.fresh.Report = tmuxdesk.Report{Own: true}
	c.m.agents.SetOutsideOps(filepath.Join(claudecode.ConfigDir(c.userHome), "sessions"), func(pid int) (string, error) {
		if pid == codexNewPID {
			return listedStart, nil
		}
		return psStandIn(pid)
	}, nil)
	c.closesThrough(t)
	c.newThread(t, codexNewThread)
	c.show(t, idleScreen)
	n := c.node(t)
	if since, err := time.Parse(time.RFC3339Nano, n.ResumeSince); n.ResumeID != codexNewThread || err != nil || !since.Before(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("learned %q since %q", n.ResumeID, n.ResumeSince)
	}
	if _, id, why := c.m.tv.RowConversation(programs.ByID(programs.IDCodex).RowKey(c.name)); id != codexNewThread || why != "" {
		t.Fatalf("a start again would continue %q (%s)", id, why)
	}
}

// codexMCPList is what the person's Codex says of its MCP servers: one a
// plugin brings (node_repl, as the ChatGPT app's computer use starts it), one
// of the config with the same program, and one that is turned off.
const codexMCPList = `[
  {"name": "cua_repl", "enabled": true, "disabled_reason": null, "transport": {"type": "stdio", "command": "/Applications/ChatGPT.app/Contents/Resources/cua_node/bin/node_repl", "args": ["--require-browser-access"], "env": null, "env_vars": [], "cwd": null}},
  {"name": "node_repl", "enabled": true, "disabled_reason": null, "transport": {"type": "stdio", "command": "/Applications/ChatGPT.app/Contents/Resources/cua_node/bin/node_repl", "args": [], "env": null, "env_vars": [], "cwd": null}},
  {"name": "computer-use", "enabled": false, "disabled_reason": null, "transport": {"type": "stdio", "command": "/Applications/ChatGPT.app/Contents/Resources/cua", "args": [], "env": null, "env_vars": [], "cwd": null}}
]`

// codexStandIn writes a stand-in codex program that answers "mcp list
// --json" with codexMCPList (or fails, when it fails), and notes each time
// it is asked, with its words, folder and Codex home, in the file asked
// names.
func codexStandIn(t *testing.T, fails bool) (program, asked string) {
	t.Helper()
	dir := t.TempDir()
	program, asked = filepath.Join(dir, "codex"), filepath.Join(dir, "asked")
	answer := "cat <<'EOF'\n" + codexMCPList + "\nEOF\n"
	if fails {
		answer = "echo 'Error: config could not be read' >&2\nexit 1\n"
	}
	script := "#!/bin/sh\n" +
		"echo \"$* | $(pwd -P) | $CODEX_HOME\" >> '" + asked + "'\n" +
		"[ \"$*\" = 'mcp list --json' ] || exit 2\n" + answer
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return program, asked
}

// Codex keeps its MCP servers running as its own children, each in a
// process group of its own: the ones Codex itself names (a plugin's too) are
// no background commands, and :close goes ahead. A command the agent left
// running in the background (a sleep from its shell, a server's program
// under another command) still keeps :close from stopping it, and so does
// everything when Codex can't say which servers it runs. Codex is asked only
// when such a child is there. A helper Codex ships beside its own program
// (codex-code-mode-host) is Codex's own too, but not the same program from
// another folder, nor one a shell started.
func TestCloseACodexAgentWithItsMCPServersRunning(t *testing.T) {
	const repl = "/Applications/ChatGPT.app/Contents/Resources/cua_node/bin/node_repl"
	servers := "71500 71000 71500 12:00 " + repl + " --require-browser-access\n71501 71500 71500 11:00 node worker.js\n" +
		"71510 71000 71510 12:00 " + repl + "\n"
	for name, tc := range map[string]struct {
		children   string
		codexFails bool
		refused    bool
	}{
		"its MCP servers":            {children: servers},
		"nothing beside it":          {codexFails: true},
		"a background command":       {children: "71600 71000 71600 12:00 sleep 600\n", refused: true},
		"a disabled server's":        {children: "71700 71000 71700 12:00 /Applications/ChatGPT.app/Contents/Resources/cua\n", refused: true},
		"the servers and a sleep":    {children: servers + "71600 71000 71600 12:00 sleep 600\n", refused: true},
		"a server under timeout":     {children: "71800 71000 71800 12:00 timeout 600 " + repl + "\n", refused: true},
		"codex can't tell":           {children: servers, codexFails: true, refused: true},
		"a server's other argument":  {children: "71900 71000 71900 12:00 " + repl + " --other\n", refused: true},
		"codex's own helper":         {children: "72000 71000 72000 12:00 {codex}/codex-code-mode-host --stdio\n", codexFails: true},
		"the helper from elsewhere":  {children: "72000 71000 72000 12:00 {elsewhere}/codex-code-mode-host --stdio\n", refused: true},
		"another program beside it":  {children: "72000 71000 72000 12:00 {codex}/dev-server --port 3000\n", codexFails: true, refused: true},
		"the helper through a shell": {children: "72000 71000 72000 12:00 /bin/sh -c {codex}/codex-code-mode-host\n", refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCodexCloseEnv(t)
			useRealBackground(t)
			program, asked := codexStandIn(t, tc.codexFails)
			elsewhere := t.TempDir()
			for _, d := range []string{filepath.Dir(program), elsewhere} {
				for _, name := range []string{"codex-code-mode-host", "dev-server"} {
					if err := os.WriteFile(filepath.Join(d, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
						t.Fatal(err)
					}
				}
			}
			children := strings.NewReplacer("{codex}", filepath.Dir(program), "{elsewhere}", elsewhere).Replace(tc.children)
			table := "    1     0     1 10-00:00:00 /sbin/launchd\n71000     1 71000 01:00:00 " + program + " --model gpt-x\n" + children
			t.Cleanup(claudecode.SetProcessTable(func() (string, error) { return table, nil }))
			selectAgent(t, c.m, c.name)
			colon(c.m, "close")
			switch {
			case tc.refused && (c.m.closing.phase != closeNone || !strings.Contains(c.m.notice, "still running")):
				t.Errorf("not refused: phase %v notice %q", c.m.closing.phase, c.m.notice)
			case !tc.refused && c.m.closing.phase != closeConfirm:
				t.Errorf("refused: %q", c.m.notice)
			}
			data, _ := os.ReadFile(asked)
			if tc.children == "" || strings.Contains(tc.children, " 12:00 {codex}/codex") {
				if len(data) != 0 {
					t.Errorf("codex was asked with no child beside it: %q", data)
				}
				return
			}
			dir, err := filepath.EvalSymlinks(c.wt)
			if err != nil {
				t.Fatal(err)
			}
			want := "mcp list --json | " + dir + " | " + os.Getenv("CODEX_HOME")
			lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
			for _, l := range lines {
				if l != want {
					t.Errorf("codex was asked %q, want %q", data, want)
					break
				}
			}
		})
	}
}
