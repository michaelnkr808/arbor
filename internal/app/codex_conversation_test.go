package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const codexSharedFolder = "Arbor can't yet tell which Codex conversation is this agent's when the folder is shared"

// codexThreadIn gives Codex's own files (a CODEX_HOME of the test's own) one
// conversation of the terminal program in folder dir, started after the
// panes the tests list were made, and returns its id.
func codexThreadIn(t *testing.T, dir string) string {
	t.Helper()
	home := os.Getenv("CODEX_HOME")
	if home == "" || !strings.HasPrefix(home, os.TempDir()) {
		home = t.TempDir()
		t.Setenv("CODEX_HOME", home)
	}
	id := "0193-" + filepath.Base(dir)
	day := filepath.Join(home, "sessions", "2026", "12", "01")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"` + dir + `","originator":"codex-tui","source":"cli","timestamp":"2026-12-01T10:00:00.000Z"}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-2026-12-01T10-00-00-"+id+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	return id
}

func codexPaneLineIn(name, pane, dir string) string {
	k := programs.ByID(programs.IDCodex)
	return name + "\t" + pane + "\t" + k.Process() + "\t" + dir + "\t1700000000\t/usr/bin/env " + k.Program
}

func TestACodexAgentStartedInTheProjectFolderGetsARecordAndOneSentence(t *testing.T) {
	t.Setenv("CODEX_HOME", t.TempDir())
	e := newDeskEnv(t)
	m := e.m
	canStart(m)
	name := "cx-folder"
	m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: tree.RuntimeCodex, Program: tmuxdesk.ProgramCodex, ProjectID: e.a.ID,
		Dir: e.a.Path, Pane: "%1", PID: 71000, Start: listedStart, Model: "gpt-x", Effort: "high"})
	m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(codexPaneLineIn(name, "%1", e.a.Path))
	setCapture(t, idleScreen)
	e.listing()
	codexThreadIn(t, e.a.Path)
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	n := agentNamed(onDisk(t, e.ws, e.a), name)
	if n == nil || !n.Kept || n.Status == tree.StatusKilled || n.Process.TmuxSession != name || n.Process.TmuxPane != "%1" || n.ClaudeCwd != e.a.Path {
		t.Fatalf("the record: %+v", n)
	}
	if n.AgentModel != "gpt-x" || n.AgentEffort != "high" || n.ResumeID != "" {
		t.Errorf("model %q, effort %q, conversation %q", n.AgentModel, n.AgentEffort, n.ResumeID)
	}
	goView(m, common.ViewAgents)
	m.agents.PointAgentsAt(programs.ByID(programs.IDCodex).RowKey(name))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_ = oneScreenText(m)
	press(m, "w")
	if m.notice != codexSharedFolder {
		t.Errorf("w: %q", m.notice)
	}
	command(m, "restart")
	if said := m.notice + "\n" + oneScreenText(m); !strings.Contains(said, codexSharedFolder) || strings.Contains(said, "no record") {
		t.Errorf(":restart: %q", said)
	}
}

// codexInWorktree starts a Codex agent in a new worktree of its own, as the
// c picker does, and lists its pane for a few polls.
func codexInWorktree(t *testing.T) (e *deskEnv, name, wt string) {
	t.Helper()
	t.Setenv("CODEX_HOME", t.TempDir())
	e = newDeskEnv(t)
	m := e.m
	canStart(m)
	name = "wt-cx"
	wt = filepath.Join(e.ws.Home(), "worktrees", e.a.ID, name)
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: tree.RuntimeCodex, Program: tmuxdesk.ProgramCodex, ProjectID: e.a.ID,
		Wt: &agentsview.WorktreeMade{Path: wt, Branch: "arbor/" + name, Base: "main", Title: "branch: " + name, Pane: "%1", PID: 71000, Start: listedStart, Server: name}})
	m.agents.Inner().Polling = false
	e.setSessions(name)
	e.setPanes(codexPaneLineIn(name, "%1", wt))
	setCapture(t, idleScreen)
	e.listing()
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	return e, name, wt
}

func TestACodexAgentInItsOwnWorktreeLearnsItsConversationFromCodexsFiles(t *testing.T) {
	e, name, wt := codexInWorktree(t)
	n := agentNamed(onDisk(t, e.ws, e.a), name)
	if n == nil || n.WorktreePath != wt || n.ResumeID != "" {
		t.Fatalf("the record before Codex wrote a conversation: %+v", n)
	}
	id := codexThreadIn(t, wt)
	e.poll(t)
	if n = agentNamed(onDisk(t, e.ws, e.a), name); n.ResumeID != id {
		t.Errorf("conversation %q, want %q", n.ResumeID, id)
	}
}

func TestTwoCodexAgentsInOneWorktreeLearnNoConversation(t *testing.T) {
	e, name, wt := codexInWorktree(t)
	codexThreadIn(t, wt)
	e.setSessions(name, "cx-guest")
	e.setPanes(codexPaneLineIn(name, "%1", wt), codexPaneLineIn("cx-guest", "%2", wt))
	for i := 0; i < 3; i++ {
		e.poll(t)
	}
	if n := agentNamed(onDisk(t, e.ws, e.a), name); n == nil || n.ResumeID != "" {
		t.Errorf("learned a conversation while another Codex agent works in the same folder: %+v", n)
	}
}

func TestRWithoutClaudeCodeIsJudgedByTheAgentsThatRun(t *testing.T) {
	e := newDeskEnv(t)
	otherProgramOnPath(t)
	send(e.m, tea.WindowSizeMsg{Width: 120, Height: 40})
	keen := recordedAgent(e.m.tree, "keen", "conv-keen", e.a.Path, 4100)
	keen.StoppedByRestart = true
	e.poll(t)
	t.Cleanup(hideClaude(t, e.bin))
	e.poll(t)
	if !e.m.agents.ClaudeListUnknown() {
		t.Fatal("Claude Code's list is known")
	}
	waiting := false
	for _, r := range e.m.agents.RestartRows() {
		waiting = waiting || r.Name == "keen" && r.NodeRow
	}
	if !waiting {
		t.Fatalf("no row of the record waiting for R: %+v", e.m.agents.RestartRows())
	}
	if e.m.refuseOnUnknownClaude("R", "") || e.m.notice == claudeUnknownRefusal {
		t.Errorf("R refused for a Claude record that only waits for R: %q", e.m.notice)
	}
}

func stoppedRecord(t *testing.T, m *Model, name, rt string) *tree.Node {
	t.Helper()
	n, err := m.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	n.ClaudeID, n.ClaudeName, n.Kept, n.AgentRuntime = "term-"+name, name, true, rt
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = name, "%1", 100
	n.ResumeID, n.ClaudeCwd, n.StoppedByRestart = "conv-"+name, dir, true
	if rt == tree.RuntimeCodex {
		n.WorktreePath = dir
	}
	return n
}

func pressRWith(t *testing.T, claude, codex bool) *Model {
	t.Helper()
	sc := oneScene(t, 120, 30)
	m := sc.m
	stoppedRecord(t, m, "keen", tree.RuntimeClaude)
	stoppedRecord(t, m, "brisk", tree.RuntimeCodex)
	stoppedRecord(t, m, "calm", tree.RuntimeCodex)
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin, d.CodexBin = "sh", "sh", "sh"
	if !claude {
		d.ClaudeBin = filepath.Join(t.TempDir(), "claude")
	}
	if !codex {
		d.CodexBin = filepath.Join(t.TempDir(), "codex")
	}
	m.agents.EnableDesk(d)
	press(m, "R")
	return m
}

func TestRWithOnlyCodexOffersTheCodexAgentsAndNamesTheClaudeOneOnce(t *testing.T) {
	m := pressRWith(t, false, true)
	if !m.tv.RestorePending() {
		t.Fatalf("R did not ask; notice %q", m.notice)
	}
	q := m.tv.RestorePrompt()
	if !strings.HasPrefix(q, "Restore 2 agents? y/n") || !strings.Contains(q, "not offered: keen (Claude Code wasn't found on PATH") {
		t.Errorf("question = %q", q)
	}
}

func TestRWithOnlyClaudeOffersTheClaudeAgentAndFoldsTheCodexOnesIntoOneLine(t *testing.T) {
	m := pressRWith(t, true, false)
	if !m.tv.RestorePending() {
		t.Fatalf("R did not ask; notice %q", m.notice)
	}
	q := m.tv.RestorePrompt()
	if !strings.HasPrefix(q, "Restore 1 agent? y/n") || strings.Count(q, "Codex wasn't found") != 1 ||
		!strings.Contains(q, "not offered: brisk, calm (Codex wasn't found on PATH") {
		t.Errorf("question = %q", q)
	}
}
