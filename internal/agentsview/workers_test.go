package agentsview

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func workerRig(t *testing.T) (*branchRig, *tree.Node) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	r := newBranchRig(t, tree.RuntimeClaude)
	c := claudecode.New()
	c.Bin = "/usr/bin/true"
	r.s.claude = c
	r.s.desk.OpenCodeBin = "/usr/bin/true"
	bin := t.TempDir()
	for _, name := range []string{"grok", "agy", "muse"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	git := exec.Command("git", "init", "-q", "-b", "main", r.alpha.Path)
	git.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	boss, err := r.h.tree.AddAgentNode(tree.RootID, "boss", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	boss.Process.TmuxSession = "boss"
	return r, boss
}

func approvedWorker(t *testing.T, r *branchRig, program, model string) WorkerStart {
	t.Helper()
	ws := r.h.ws
	now := r.s.QuietNow(r.s.now())
	req, err := ws.AskWorker(workspace.WorkerAsk{ProjectID: r.alpha.ID, Asker: "boss", Name: "w1", Program: program, Model: model, Task: "fix the flaky test"}, now)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := ws.SnapshotRequest(req.ID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := ws.BeginApprove(req.ID, snap.Hash, now, func(string) (bool, error) { return false, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	return WorkerStart{RequestID: req.ID, Attempt: res.Attempt, ProjectID: r.alpha.ID, Parent: "boss", Name: "w1", Program: program, Model: model, Task: req.Task}
}

func TestAWorkerStartsOnEveryProgramInAWorktreeOfItsOwnUnderItsParent(t *testing.T) {
	for _, program := range workspace.RoleBackends() {
		t.Run(program, func(t *testing.T) {
			r, boss := workerRig(t)
			k := programs.ByID(program)
			s := approvedWorker(t, r, program, "")
			cmd, why := r.s.StartWorker(s)
			if cmd == nil || why != "" {
				t.Fatalf("why %q", why)
			}
			msg, _ := cmd().(AgentStartedMsg)
			if msg.Err != nil {
				t.Fatalf("start: %v", msg.Err)
			}
			if len(r.opts) != 1 {
				t.Fatalf("starts %+v", r.opts)
			}
			o := r.opts[0]
			if ran := programs.ByProgram(o.Program).ID; ran != program && !(o.Program == "" && program == workspace.BackendClaudeCode) || !strings.HasPrefix(o.Dir, "/home/worktrees/") || !slices.Contains(r.g.calls, "worktree:main") {
				t.Errorf("program %q dir %q calls %v", o.Program, o.Dir, r.g.calls)
			}
			if msg.Wt == nil || msg.Wt.ParentName != "boss" || msg.Worker == nil || msg.Worker.Parent != "boss" {
				t.Fatalf("worktree %+v worker %+v", msg.Wt, msg.Worker)
			}
			carried := msg.FirstMessage
			if len(o.Args) == 1 {
				carried += o.Args[0]
			}
			if o.PromptFile != "" {
				data, _ := os.ReadFile(o.PromptFile)
				carried += string(data)
			}
			if !strings.Contains(carried, "fix the flaky test") || !strings.Contains(carried, "You are a worker in") {
				t.Errorf("the task and the worker's lines did not go in the way %s takes its identity prompt: %q", k.Name, carried)
			}
			if msg.Worker.Kickoff == k.FirstPromptIsTurn() {
				t.Errorf("kickoff %v for %s", msg.Worker.Kickoff, k.Name)
			}
			r.s.HandleAgentStarted(msg)
			node := tmuxNodeIn(r.h.tree, msg.Name)
			if node == nil || node.ParentAgentID != boss.ID || node.ParentID != boss.ID || node.WorktreePath != msg.Wt.Path || node.AgentRuntime != k.Runtime {
				t.Fatalf("node %+v", node)
			}
			marked, _ := r.s.finishWorker(msg)().(SpecialistMarkedMsg)
			if !strings.HasPrefix(marked.Note, "Started w1 as a worker of boss") || strings.Contains(marked.Note, ", but ") {
				t.Errorf("note %q", marked.Note)
			}
			p, _, _ := r.h.ws.ProjectByID(r.alpha.ID)
			if parent, ok := p.WorkerParent("w1"); !ok || parent != "boss" {
				t.Errorf("parent %q %v", parent, ok)
			}
			if req, _, _ := r.h.ws.ReadRequest(s.RequestID); req.State != workspace.RequestStarted || req.Outcome != "w1" {
				t.Errorf("request %+v", req)
			}
			_, mail, _ := r.h.ws.LoadHeldMail()
			if got := len(mail) == 1 && mail[0].To == "w1" && mail[0].From == "boss" && strings.Contains(mail[0].Text, "fix the flaky test"); got != msg.Worker.Kickoff {
				t.Errorf("mail %+v, kickoff %v", mail, msg.Worker.Kickoff)
			}
		})
	}
}

func TestAWorkersModelOfAnotherFamilyIsRefusedAtTheStart(t *testing.T) {
	r, _ := workerRig(t)
	cmd, why := r.s.StartWorker(WorkerStart{ProjectID: r.alpha.ID, Parent: "boss", Name: "w1", Program: workspace.BackendCodex, Model: "opus", Task: "x"})
	if cmd != nil || !strings.Contains(why, "model opus on Codex") || len(r.opts) != 0 {
		t.Errorf("cmd %v why %q", cmd != nil, why)
	}
}

func TestAWorkerNeedsAGitRepositoryAndAParentInPosition(t *testing.T) {
	r, _ := workerRig(t)
	if cmd, why := r.s.StartWorker(WorkerStart{ProjectID: r.alpha.ID, Parent: "someone", Name: "w1", Program: workspace.BackendCodex, Task: "x"}); cmd != nil || !strings.Contains(why, "no longer the lead or a specialist") {
		t.Errorf("a parent out of position: %v %q", cmd != nil, why)
	}
	if err := os.RemoveAll(filepath.Join(r.alpha.Path, ".git")); err != nil {
		t.Fatal(err)
	}
	if cmd, why := r.s.StartWorker(WorkerStart{ProjectID: r.alpha.ID, Parent: "boss", Name: "w1", Program: workspace.BackendCodex, Task: "x"}); cmd != nil || !strings.Contains(why, "not in a git repository") {
		t.Errorf("no repository: %v %q", cmd != nil, why)
	}
}

func TestArborWorkersAreFoldedUnderTheirParent(t *testing.T) {
	s, _, alpha, _ := newState(t)
	p := alpha
	p.Lead = "boss"
	p.Workers = []workspace.WorkerLink{{Name: "w1", Parent: "boss"}, {Name: "w2", Parent: "boss"}}
	s.agents.Projects = map[string]workspace.Project{alpha.ID: p}
	row := func(name string) Row {
		return Row{Key: "tmux:" + name, TmuxName: name, ProjectID: alpha.ID, AgentRow: ui.AgentRow{Name: name}, Rank: RankIdle}
	}
	needy := row("w2")
	needy.Rank = RankNeedsYou
	needy.Warn = true
	rows := []Row{row("w1"), row("boss"), row("other"), needy}
	keys := func(rows []Row) []string {
		var out []string
		for _, r := range rows {
			out = append(out, r.Key)
		}
		return out
	}
	folded := s.nestArborWorkers(rows)
	if got, want := keys(folded), []string{"tmux:boss", "arbor-workers:tmux:boss", "tmux:other"}; !slices.Equal(got, want) {
		t.Fatalf("folded %v, want %v", got, want)
	}
	line := folded[1]
	if !line.WorkersGroup || line.LeadKey != "tmux:boss" || !strings.Contains(line.Name, "2 Arbor workers · 1 needs you") {
		t.Errorf("line %+v", line)
	}
	s.setWorkersOpen(line, true)
	open := s.nestArborWorkers(rows)
	if got, want := keys(open), []string{"tmux:boss", "arbor-workers:tmux:boss", "tmux:w1", "tmux:w2", "tmux:other"}; !slices.Equal(got, want) {
		t.Fatalf("open %v, want %v", got, want)
	}
	if !strings.HasPrefix(open[2].Indent, "  ") {
		t.Errorf("a worker is not indented: %q", open[2].Indent)
	}
	p.Workers = nil
	s.agents.Projects = map[string]workspace.Project{alpha.ID: p}
	if got := keys(s.nestArborWorkers(rows)); !slices.Equal(got, keys(rows)) {
		t.Errorf("with no workers the rows changed: %v", got)
	}
}

func TestAnAutoStartNeverStartsAnOpenCodeWorker(t *testing.T) {
	r, _ := workerRig(t)
	cmd, why := r.s.StartWorker(WorkerStart{ProjectID: r.alpha.ID, Parent: "boss", Name: "w1", Program: workspace.BackendOpenCode, Task: "x", Auto: true})
	if cmd != nil || !strings.Contains(why, "OpenCode worker waits for the owner's y") || len(r.opts) != 0 {
		t.Errorf("cmd %v why %q starts %d", cmd != nil, why, len(r.opts))
	}
	if cmd, why := r.s.StartWorker(WorkerStart{ProjectID: r.alpha.ID, Parent: "boss", Name: "w1", Program: workspace.BackendOpenCode, Task: "x"}); cmd == nil || why != "" {
		t.Errorf("the owner's y on an OpenCode worker was refused: %q", why)
	}
}

func TestAWorkersLinkGoesOnceItHasEndedSoItsNameIsFreeAgain(t *testing.T) {
	r, _ := workerRig(t)
	ws := r.h.ws
	for _, name := range []string{"w1", "w2"} {
		if err := ws.AddWorker(r.alpha.ID, name, "boss"); err != nil {
			t.Fatal(err)
		}
	}
	load := func() workspace.Project {
		p, _, _ := ws.ProjectByID(r.alpha.ID)
		r.s.agents.Projects = map[string]workspace.Project{p.ID: p}
		return p
	}
	load()
	r.s.forgetGoneWorkerLinks(map[string]bool{"boss": true, "w1": true, "w2": true}, time.Now().Add(-time.Hour))
	if p := load(); len(p.Workers) != 2 {
		t.Fatalf("links made after the poll began were dropped: %+v", p.Workers)
	}
	r.s.forgetGoneWorkerLinks(map[string]bool{"boss": true, "w2": true}, time.Now().Add(time.Second))
	p := load()
	if _, ok := p.WorkerParent("w1"); ok {
		t.Errorf("the ended worker w1 is still a worker of boss: %+v", p.Workers)
	}
	if parent, ok := p.WorkerParent("w2"); !ok || parent != "boss" {
		t.Errorf("the running worker w2 lost its parent: %+v", p.Workers)
	}
}

func TestAWorkersLinkGoesWhenItsParentHasLeftItsPositionAndEnded(t *testing.T) {
	r, _ := workerRig(t)
	ws := r.h.ws
	if err := ws.AddWorker(r.alpha.ID, "w1", "old-boss"); err != nil {
		t.Fatal(err)
	}
	p, _, _ := ws.ProjectByID(r.alpha.ID)
	r.s.agents.Projects = map[string]workspace.Project{p.ID: p}
	r.s.forgetGoneWorkerLinks(map[string]bool{"boss": true, "w1": true}, time.Now().Add(time.Second))
	if p, _, _ := ws.ProjectByID(r.alpha.ID); len(p.Workers) != 0 {
		t.Errorf("a link to a parent that ended and holds no position stayed: %+v", p.Workers)
	}
}

func TestACodexWorkersFirstMessageIsCalledItsTask(t *testing.T) {
	r, _ := workerRig(t)
	r.s.HandlePromptSent(PromptSentMsg{Name: "w1", Task: true})
	if got := r.s.host.Notice(); got != "Sent its task to w1 as its first message" {
		t.Errorf("worker notice %q", got)
	}
	r.s.HandlePromptSent(PromptSentMsg{Name: "w1", Task: true, Err: tmuxdesk.ErrComposerNotShown})
	if got := r.s.host.Notice(); strings.Contains(got, "identity prompt") || !strings.Contains(got, "paste its task yourself") {
		t.Errorf("worker blocked notice %q", got)
	}
	r.s.HandlePromptSent(PromptSentMsg{Name: "cx"})
	if got := r.s.host.Notice(); got != "Sent the identity prompt to cx as its first message" {
		t.Errorf("identity notice %q", got)
	}
}

func TestAFoldedWorkerStillGetsItsMail(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeCodex)
	pane := func(name, id string) CodexPane {
		return CodexPane{Name: name, State: CodexIdle, Path: r.alpha.Path, PaneID: id, ProjectID: r.alpha.ID, ProjectName: r.alpha.Name, Found: true}
	}
	r.s.agents.CodexPanes = []CodexPane{pane("boss", "%1"), pane("w1", "%2")}
	if err := r.h.ws.SetProjectLead(r.alpha.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := r.h.ws.AddWorker(r.alpha.ID, "w1", "boss"); err != nil {
		t.Fatal(err)
	}
	r.s.reloadProjectInMemory(r.alpha.ID)
	has := func(rows []Row) bool {
		for _, row := range rows {
			if row.TmuxName == "w1" && !row.Head {
				return true
			}
		}
		return false
	}
	if has(r.s.agentRowsWith(true)) {
		t.Fatal("the worker is not folded under its lead on screen")
	}
	if !has(r.s.agentRowsWith(false)) {
		t.Fatal("the folded worker is missing from the rows that ignore folds")
	}
	_, _, gone, missing, _ := r.s.heldAgent(workspace.HeldMessage{Agent: "w1", Project: r.alpha.ID})
	if missing || gone != "" {
		t.Errorf("mail for a folded worker is held as %q (missing %v)", gone, missing)
	}
}
