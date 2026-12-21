package agentsview

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// fakeGit records the steps of a branch and fails the one named in fail.
type fakeGit struct {
	calls []string
	fail  string
	repo  bool // SnapshotRepo was used
	// root is what RepoRoot answers ("" means the folder asked about);
	// rootErr makes it fail.
	root    string
	rootErr error
	// untracked and untrackedErr are what UntrackedSize answers.
	untracked    int64
	untrackedErr error
}

func (g *fakeGit) UntrackedSize(context.Context, string) (int64, error) {
	return g.untracked, g.untrackedErr // a read: not one of the recorded steps
}

func (g *fakeGit) step(name string) error {
	g.calls = append(g.calls, name)
	if g.fail == name {
		return errors.New(name + " failed")
	}
	return nil
}
func (g *fakeGit) Snapshot(context.Context, string, string) (*gitwork.SnapshotResult, error) {
	if err := g.step("snapshot"); err != nil {
		return nil, err
	}
	return &gitwork.SnapshotResult{Commit: "snap123", At: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}, nil
}
func (g *fakeGit) SnapshotRepo(ctx context.Context, d, n string) (*gitwork.SnapshotResult, error) {
	g.repo = true
	return g.Snapshot(ctx, d, n)
}
func (g *fakeGit) UniqueSlug(_ context.Context, _, _, want string) (string, error) {
	return want, g.step("slug")
}
func (g *fakeGit) CreateWorktree(_ context.Context, _, _, slug, commit string) (string, string, error) {
	if err := g.step("worktree:" + commit); err != nil {
		return "", "", err
	}
	return "/home/worktrees/p1/" + slug, "arbor/" + slug, nil
}
func (g *fakeGit) RemoveWorktree(context.Context, string, string, gitwork.RemoveReason) error {
	return g.step("remove")
}
func (g *fakeGit) DeleteUnstartedBranch(_ context.Context, _, branch, tip string) error {
	return g.step("delete:" + branch + "@" + tip)
}

type branchRig struct {
	s      *State
	h      *fakeHost
	g      *fakeGit
	parent *tree.Node
	opts   []tmuxdesk.StartOptions
	failAt bool
	alpha  workspace.Project
}

func newBranchRig(t *testing.T, runtime string) *branchRig {
	t.Helper()
	s, h, alpha, _ := newState(t)
	r := &branchRig{s: s, h: h, g: &fakeGit{}, alpha: alpha}
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin, d.CodexBin = "/usr/bin/true", "/usr/bin/true", "/usr/bin/true"
	s.EnableDesk(d)
	s.agents.Ctx = context.Background()
	s.agents.Started = map[string]StartedAgent{}
	s.SetBranchOps(r.g, func(_ context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		r.g.calls = append(r.g.calls, "start")
		r.opts = append(r.opts, o)
		if r.failAt {
			return tmuxdesk.Started{}, errors.New("tmux said no")
		}
		return tmuxdesk.Started{Name: o.Name, Pane: "%7", PID: 4242}, r.g.step("started")
	})
	p, err := h.tree.AddAgentNode(tree.RootID, "parent", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	p.Kept, p.BaseBranch, p.AgentRuntime = true, "main", runtime
	if runtime == tree.RuntimeCodex {
		p.ClaudeID = "cx1"
		s.agents.CodexPanes = []CodexPane{{Name: "cx1", Path: alpha.Path, PaneID: "%1"}}
		// no thread file exists, so a Codex fork id is found only through the codex home
		home := t.TempDir()
		t.Setenv("CODEX_HOME", home)
		dir := filepath.Join(home, "sessions", "2026", "01", "02")
		_ = os.MkdirAll(dir, 0o755)
		line := `{"type":"session_meta","payload":{"id":"thread-9","cwd":"` + alpha.Path + `","originator":"codex-tui","source":"cli"}}` + "\n"
		_ = os.WriteFile(filepath.Join(dir, "rollout-2026-01-02T00-00-00-thread-9.jsonl"), []byte(line), 0o644)
	} else {
		p.ClaudeID = "P1"
		place(s, map[string]workspace.Project{"P1": alpha}, claudecode.Session{ID: "P1", SessionID: "sess-long", Cwd: alpha.Path, Kind: claudecode.KindInteractive, State: claudecode.StateIdle})
	}
	r.parent = p
	return r
}

// run executes a command and feeds its message back to the view.
func (r *branchRig) run(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatalf("no command; notice: %q", r.h.notice)
	}
	msg := cmd()
	if next, _ := r.s.Update(msg); next != nil {
		_ = next // follow-up polls are not needed here
	}
}

// branch asks the question and answers it. Enter measures the new files, takes
// the snapshot and starts the branch, with no second question.
func (r *branchRig) branch(t *testing.T, instruction string) {
	t.Helper()
	r.ask(t)
	r.enter(t, instruction)
}

// enter presses Enter on the open question and follows the steps it starts: the
// size check, the snapshot, the start. It stops at a warning that waits.
func (r *branchRig) enter(t *testing.T, instruction string) {
	t.Helper()
	cmd := r.s.AcceptBranchInstruction(instruction)
	for step := 0; cmd != nil && step < 4; step++ {
		msg := cmd()
		cmd, _ = r.s.Update(msg)
		if _, started := msg.(AgentStartedMsg); started {
			return
		}
	}
}

func (r *branchRig) ask(t *testing.T) {
	t.Helper()
	if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil {
		t.Fatalf("unexpected command from the first question")
	}
	if r.s.agents.Prompt.branch == nil {
		t.Fatalf("no question opened; notice: %q", r.h.notice)
	}
}

func TestAgentBranchOrderForkArgsAndNesting(t *testing.T) {
	for _, runtime := range []string{tree.RuntimeClaude, tree.RuntimeCodex} {
		t.Run(runtime, func(t *testing.T) {
			r := newBranchRig(t, runtime)
			r.branch(t, "try the other way")
			if !r.g.repo {
				t.Errorf("the snapshot was not of the repo")
			}
			if !strings.Contains(r.h.notice, "03:04:05") {
				t.Errorf("the notice after the start does not say when the snapshot was taken: %q", r.h.notice)
			}
			if got := strings.Join(r.g.calls, ","); got != "snapshot,slug,worktree:snap123,start,started" {
				t.Fatalf("order = %q", got)
			}
			o := r.opts[0]
			if o.Fork == nil || o.Fork.Instruction != "try the other way" || !strings.HasPrefix(o.Dir, "/home/worktrees/p1/") {
				t.Fatalf("opts = %+v", o)
			}
			wantFrom, wantProg := "sess-long", tmuxdesk.ProgramClaude
			if runtime == tree.RuntimeCodex {
				wantFrom, wantProg = "thread-9", tmuxdesk.ProgramCodex
			}
			if o.Fork.From != wantFrom || o.Program != wantProg {
				t.Errorf("fork from %q program %q", o.Fork.From, o.Program)
			}
			// The fork is named after its own tmux session (tmuxdesk puts
			// --name in for Claude), never after the parent it was forked from.
			if !o.NameAsSession {
				t.Error("the branch's conversation is not named after its own tmux session")
			}
			kids := r.h.tree.Children(r.parent.ID)
			if len(kids) != 1 {
				t.Fatalf("children = %d", len(kids))
			}
			k := kids[0]
			info, ok := k.BranchInfo()
			if k.Type != tree.NodeAgent || k.BranchKind != tree.BranchAgent || !ok || !k.Kept || k.LiveKey != map[string]string{tree.RuntimeClaude: "tmux:", tree.RuntimeCodex: "codex:"}[runtime]+o.Name ||
				info.Fork != "snap123" || info.Base != "main" || info.Parent != r.parent.ID || info.Branch != "arbor/"+o.Name || k.AgentRuntime != runtime ||
				info.Session != o.Name || info.Pane != "%7" || info.PID != 4242 {
				t.Errorf("child = %+v info %+v", k, info)
			}
			if _, ok := r.s.agents.Started[o.Name]; !ok || r.s.agents.StartingAgent {
				t.Error("the start was not recorded")
			}
		})
	}
}

func TestAgentBranchStopsAtTheFirstFailingStep(t *testing.T) {
	for _, step := range []string{"snapshot", "slug", "worktree:snap123", "start"} {
		t.Run(step, func(t *testing.T) {
			r := newBranchRig(t, tree.RuntimeClaude)
			r.g.fail = step
			r.failAt = step == "start"
			if step == "start" {
				r.g.fail = ""
			}
			r.branch(t, "go")
			calls := strings.Join(r.g.calls, ",")
			order := []string{"snapshot", "slug", "worktree:snap123", "start"}
			// Nothing after the failing step ran, except the clean-up of a worktree that was made.
			for i, name := range order {
				ran := strings.Contains(","+calls+",", ","+name+",")
				if i > stepIndex(order, step) && ran {
					t.Errorf("%s ran after %s failed: %s", name, step, calls)
				}
			}
			if len(r.h.tree.Children(r.parent.ID)) != 0 {
				t.Error("a node was made for a failed branch")
			}
			if step == "start" && !strings.Contains(calls, "remove,delete:arbor/") {
				t.Errorf("the worktree of the failed start was not taken back: %s", calls)
			}
			if !strings.Contains(r.h.notice, "not started") && !strings.Contains(strings.ToLower(r.h.notice), "could not") {
				t.Errorf("no word of the failure: %q", r.h.notice)
			}
		})
	}
}

func stepIndex(l []string, s string) int {
	for i, v := range l {
		if v == s {
			return i
		}
	}
	return -1
}

func TestAgentBranchEscMakesNothing(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.ask(t)
	r.s.ClosePrompt() // Esc
	if got := strings.Join(r.g.calls, ","); got != "" {
		t.Errorf("calls = %q: asking and cancelling must change nothing", got)
	}
	if r.s.agents.Prompt.Header != "" {
		t.Error("the header stayed after the question closed")
	}
}

func TestAgentBranchHeaderSaysWhatEnterDoesAndTheRealSize(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.ask(t)
	h := r.s.agents.Prompt.Header
	for _, want := range []string{"Branch ", "into a new worktree from", "uncommitted work is included", "Enter starts, Esc cancels"} {
		if !strings.Contains(h, want) {
			t.Errorf("header %q lacks %q", h, want)
		}
	}
	if strings.Contains(h, "tokens") || strings.Contains(h, "replays") {
		t.Errorf("a size was shown with no figure: %q", h)
	}
	r.s.ClosePrompt()
	r.s.agents.Tokens = map[string]tokens.Figure{"claude:P1": {Tokens: 38000}}
	r.ask(t)
	if h := r.s.agents.Prompt.Header; !strings.Contains(h, "about 38k tokens") || strings.Contains(h, "130k") {
		t.Errorf("header %q should show the real size", h)
	}
}

func TestBranchHintIsTheRealSizeOrNothing(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	if got := r.s.BranchHint("claude:P1"); got != "" {
		t.Errorf("hint with no figure = %q, want nothing", got)
	}
	r.s.agents.Tokens = map[string]tokens.Figure{"claude:P1": {Tokens: 2100}, "codex:cx": {Tokens: 6000, Window: 100000}}
	if got := r.s.BranchHint("claude:P1"); !strings.Contains(got, "about 2k tokens") {
		t.Errorf("hint = %q", got)
	}
	if got := r.s.BranchHint("codex:cx"); !strings.Contains(got, "6% full") {
		t.Errorf("codex hint = %q", got)
	}
}

func TestAgentBranchNeedsTheParentsConversation(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.s.agents.Sessions = nil
	if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil || r.s.agents.Prompt.branch != nil {
		t.Error("a branch of an unknown agent opened a question")
	}
	if !strings.Contains(r.h.notice, "conversation") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestWhereChoiceDefaultsToWorktreeInARepo(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	if out, err := exec.Command("git", "-C", r.alpha.Path, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	choice := AgentChoice{Kind: ChoicePlain}
	// The name question already said Enter starts a worktree, so there
	// is no second question: the start runs straight on.
	ready := r.s.askWhere(choice, "agent1")()
	start, _ := r.s.Update(ready)
	if p := r.s.agents.Prompt; p.Stage == StageWhere || start == nil {
		t.Fatalf("a second question was asked: %q", p.Question)
	}
	r.run(t, start)
	if got := strings.Join(r.g.calls, ","); got != "slug,worktree:main,start,started" {
		t.Fatalf("calls = %q", got)
	}
	if r.opts[0].Dir != "/home/worktrees/p1/agent1" || r.opts[0].Fork != nil {
		t.Errorf("opts = %+v", r.opts[0])
	}
	if !r.opts[0].NameAsSession {
		t.Error("a fresh c start in a new worktree is not named after its tmux session (--name)")
	}
	top := r.h.tree.Children(tree.RootID)
	var made *tree.Node
	for _, n := range top {
		if n.WorktreePath != "" {
			made = n
		}
	}
	if made == nil || made.ParentID != tree.RootID || made.BaseBranch != "main" || made.WorktreeBranch != "arbor/agent1" || made.BranchKind != "" {
		t.Fatalf("worktree agent node = %+v", made)
	}
	if info, _ := made.BranchInfo(); info.Kind != tree.KindWorktreeAgent {
		t.Errorf("kind = %q", info.Kind)
	}
}

func TestWhereChoiceFolderAndEscMakeNoWorktree(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	if out, err := exec.Command("git", "-C", r.alpha.Path, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	// A repo that cannot have a worktree still asks, and Esc starts nothing.
	plan := &wherePlan{Choice: AgentChoice{Kind: ChoicePlain}, Name: "agent1", Base: "main"}
	r.s.handleWhereReady(whereReadyMsg{Plan: plan, Err: errors.New("detached HEAD")})
	if cmd := r.s.AnswerQuestion("esc"); cmd != nil || len(r.g.calls) != 0 {
		t.Error("esc started something")
	}
	r.s.handleWhereReady(whereReadyMsg{Plan: plan, Err: errors.New("detached HEAD")})
	if cmd := r.s.AnswerQuestion("f"); cmd == nil || len(r.g.calls) != 0 {
		t.Error("f should start in the project folder with no worktree step")
	}
	// ^F on the name question is the same answer without the second question.
	choice := AgentChoice{Kind: ChoicePlain}
	r.s.agents.Prompt.agent = &choice
	if cmd := r.s.AcceptAgentNameInFolder("agent2"); cmd == nil || len(r.g.calls) != 0 {
		t.Error("^F should start in the project folder with no worktree step")
	}
}

func TestWhereChoiceIsNotAskedOutsideARepo(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude) // alpha's folder has no .git (and none above the temp dir)
	if isGitRepo(r.alpha.Path) {
		t.Skip("the temp folder is inside a repository")
	}
	cmd := r.s.askWhere(AgentChoice{Kind: ChoicePlain}, "agent1")
	if cmd == nil || r.s.agents.Prompt.Stage == StageWhere {
		t.Fatal("expected a plain start with no where question")
	}
	if len(r.g.calls) != 0 {
		t.Errorf("git steps ran: %v", r.g.calls)
	}
}

func TestAgentInAnArborWorktreeBelongsToItsProject(t *testing.T) {
	_, h, alpha, _ := newState(t)
	wt := filepath.Join(h.ws.Home(), "worktrees", alpha.ID, "fix-it")
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	p, ok, err := projectForDir(h.ws, wt)
	if err != nil || !ok || p.ID != alpha.ID {
		t.Fatalf("project = %+v %v %v", p, ok, err)
	}
	if _, ok, _ := projectForDir(h.ws, filepath.Join(h.ws.Home(), "worktrees", "nope", "x")); ok {
		t.Error("an unknown project id was matched")
	}
	if p, ok, _ := projectForDir(h.ws, alpha.Path); !ok || p.ID != alpha.ID {
		t.Error("the project folder itself no longer maps")
	}
}

func TestFailedStartRemovesTheFolderAndTheNewBranch(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.failAt = true
	r.branch(t, "go")
	calls := strings.Join(r.g.calls, ",")
	if !strings.HasSuffix(calls, "start,remove,delete:arbor/go@snap123") {
		t.Fatalf("calls = %q", calls)
	}
	if strings.Contains(r.h.notice, "left behind") {
		t.Errorf("a clean rollback says something was left: %q", r.h.notice)
	}
}

func TestFailedRollbackNamesTheBranchThatWasLeft(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.failAt = true
	r.g.fail = "delete:arbor/go@snap123"
	r.branch(t, "go")
	if !strings.Contains(r.h.notice, "left behind") || !strings.Contains(r.h.notice, "arbor/go") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestBadInstructionIsRefusedBeforeTheSnapshot(t *testing.T) {
	for _, bad := range []string{"   ", "--help", strings.Repeat("x", 5000)} {
		r := newBranchRig(t, tree.RuntimeClaude)
		r.s.BeginAgentBranch(r.s.host.Project(), r.parent)
		if cmd := r.s.AcceptBranchInstruction(bad); cmd != nil || len(r.g.calls) != 0 || r.s.agents.Prompt.branch == nil {
			t.Errorf("%.10q: cmd %v, calls %v, question open %v", bad, cmd != nil, r.g.calls, r.s.agents.Prompt.branch != nil)
		}
	}
	// A missing program is refused before the snapshot as well.
	r := newBranchRig(t, tree.RuntimeClaude)
	r.s.BeginAgentBranch(r.s.host.Project(), r.parent)
	r.s.desk.ClaudeBin = "/nonexistent/claude"
	if cmd := r.s.AcceptBranchInstruction("go"); cmd != nil || len(r.g.calls) != 0 {
		t.Errorf("snapshot ran with no claude: %v", r.g.calls)
	}
}

// Regression: worktree agent: started in a new worktree, then relaunched by
// a wrapper script (cd into the worktree, claude --resume ... --name z5). Its
// record never followed the new process, because the worktree start did not
// tag its tmux session with the project (a start in the project folder does),
// and a relaunch with no prompt file is only recognised in a tagged session
// (launchedForAgent). Then w, :close and :restart refused it. Every worktree
// start (c's) and every branch start tags its session.
func TestWorktreeAndBranchStartsTagTheirSessionWithTheProject(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	if _, _, _, err := startInWorktree(context.Background(), r.g, r.s.branchStart(), r.alpha.Path, r.alpha.ID, "z5", "main", tmuxdesk.StartOptions{Name: "z5"}); err != nil {
		t.Fatal(err)
	}
	if len(r.opts) != 1 || r.opts[0].ProjectID != r.alpha.ID {
		t.Fatalf("worktree start options %+v, want project %q", r.opts, r.alpha.ID)
	}
	r.branch(t, "try something")
	if len(r.opts) != 2 || r.opts[1].ProjectID != r.alpha.ID {
		t.Fatalf("branch start options %+v, want project %q", r.opts, r.alpha.ID)
	}
	n := staleNode{ProjectID: r.alpha.ID, Session: "z5"}
	argv := func(int) ([]string, error) { return []string{"/x/claude", "--resume", "c1", "--name", "z5"}, nil }
	if !launchedForAgent(n, argv, 9, r.alpha.ID) || launchedForAgent(n, argv, 9, "") {
		t.Error("launchedForAgent: a relaunch with no prompt file is recognised by its session's tag only")
	}
}

func TestAStartTmuxMayHaveDoneKeepsTheWorktree(t *testing.T) {
	fake := testkit.InstallFake(t.TempDir(), "tmux", testkit.FakeTmuxScript())
	t.Setenv("FAKE_TMUX_LOG", filepath.Join(t.TempDir(), "tmux.log"))
	t.Setenv("FAKE_TMUX_SLOW_NEW", "5")
	for _, fork := range []bool{false, true} {
		r := newBranchRig(t, tree.RuntimeClaude)
		if out, err := exec.Command("git", "-C", r.alpha.Path, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
			t.Skipf("git init: %v %s", err, out)
		}
		d := tmuxdesk.New()
		d.TmuxBin, d.ClaudeBin, d.StartTimeout = fake, "/usr/bin/true", 300*time.Millisecond
		var err error
		r.s.SetBranchOps(r.g, func(ctx context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
			r.g.calls = append(r.g.calls, "start")
			var st tmuxdesk.Started
			o.Dir = t.TempDir()
			st, err = d.StartRecorded(ctx, o)
			return st, err
		})
		if fork {
			r.branch(t, "go")
		} else {
			ready := r.s.askWhere(AgentChoice{Kind: ChoicePlain}, "agent1")()
			start, _ := r.s.Update(ready)
			r.run(t, start)
		}
		calls := strings.Join(r.g.calls, ",")
		if !tmuxdesk.StartMayHaveRun(err) || strings.Contains(calls, "remove") || strings.Contains(calls, "delete") {
			t.Errorf("fork %v: err %v calls %q", fork, err, calls)
		}
		if !strings.Contains(r.h.notice, "may have started") || !strings.Contains(r.h.notice, "/home/worktrees/p1/") || !strings.Contains(r.h.notice, "branch arbor/") {
			t.Errorf("fork %v: notice %q", fork, r.h.notice)
		}
	}
}
