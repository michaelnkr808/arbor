package agentsview

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// fakeDiffGit records what the diff pane asked git for.
type fakeDiffGit struct {
	calls []string
	cut   bool
	err   error
}

func (g *fakeDiffGit) Diff(_ context.Context, wt, base string, _ int) (*gitwork.DiffResult, error) {
	g.calls = append(g.calls, "diff "+wt+" "+base)
	return &gitwork.DiffResult{Text: "+against " + base + "\n", Truncated: g.cut}, g.err
}

func (g *fakeDiffGit) DiffStat(_ context.Context, wt, base string) ([]gitwork.FileStat, bool, error) {
	g.calls = append(g.calls, "stat "+wt+" "+base)
	return []gitwork.FileStat{{Path: "a.go", Added: 2, Deleted: 1}}, false, g.err
}

func (g *fakeDiffGit) MergeBase(_ context.Context, wt, base string) (string, error) {
	g.calls = append(g.calls, "mergebase "+wt+" "+base)
	return "mb999", g.err
}

// diffRig has one agent in the Agents list with the cursor on it.
type diffRig struct {
	s    *State
	h    *fakeHost
	g    *fakeDiffGit
	node *tree.Node
}

func newDiffRig(t *testing.T, worktree bool) *diffRig {
	t.Helper()
	s, h, alpha, _ := newState(t)
	place(s, map[string]workspace.Project{"A1": alpha}, claudecode.Session{ID: "A1", Name: "A1", Cwd: alpha.Path, Kind: claudecode.KindInteractive, State: claudecode.StateIdle})
	n, err := h.tree.AddAgentNode(tree.RootID, "agent one", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID = "A1"
	if worktree {
		n.BranchKind, n.WorktreePath, n.WorktreeBranch, n.BaseBranch, n.ForkPoint = tree.BranchAgent, "/home/worktrees/p1/w", "arbor/w", "main", "abc1234def"
	}
	g := &fakeDiffGit{}
	s.SetDiffOps(g)
	for i, r := range s.AgentRows() {
		if r.Session != nil {
			s.agents.Cursor, s.agents.CursorKey = i, r.Key
		}
	}
	return &diffRig{s: s, h: h, g: g, node: n}
}

// d presses D and runs the command it returned, feeding the answer back.
func (r *diffRig) d(t *testing.T) {
	t.Helper()
	cmd, used := r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
	if !used {
		t.Fatal("D was not used by the Agents view")
	}
	if cmd != nil {
		r.s.Update(cmd())
	}
}

func TestDiffAsksGitForTheForkPointThenTheBaseBranch(t *testing.T) {
	r := newDiffRig(t, true)
	r.d(t)
	if got := strings.Join(r.g.calls, "|"); got != "stat /home/worktrees/p1/w abc1234def|diff /home/worktrees/p1/w abc1234def" {
		t.Fatalf("first D asked git for %q", got)
	}
	if pane, ok := r.s.diffPane(80, 20); !ok || !strings.Contains(pane, "fork point (abc1234)") || !strings.Contains(pane, "a.go") {
		t.Fatalf("fork-point pane (%v):\n%s", ok, pane)
	}
	r.g.calls = nil
	r.d(t)
	if got := strings.Join(r.g.calls, "|"); got != "mergebase /home/worktrees/p1/w main|stat /home/worktrees/p1/w mb999|diff /home/worktrees/p1/w mb999" {
		t.Fatalf("second D asked git for %q", got)
	}
	if pane, _ := r.s.diffPane(80, 20); !strings.Contains(pane, "base branch (main)") || !strings.Contains(pane, "+against mb999") {
		t.Fatalf("base pane:\n%s", pane)
	}
	r.g.calls = nil
	r.d(t)
	r.d(t) // back to normal: nothing is read
	if _, ok := r.s.diffPane(80, 20); ok || len(r.g.calls) != 0 {
		t.Errorf("third D: pane on %v, git calls %v", ok, r.g.calls)
	}
}

func TestDiffSkipsAForkPointThatWasNeverRecorded(t *testing.T) {
	r := newDiffRig(t, true)
	r.node.ForkPoint = ""
	r.d(t)
	if got := strings.Join(r.g.calls, "|"); !strings.HasPrefix(got, "mergebase ") {
		t.Errorf("with no fork point the first D should compare with the base branch, got %q", got)
	}
}

func TestDiffCapNoteIsShown(t *testing.T) {
	r := newDiffRig(t, true)
	r.g.cut = true
	r.d(t)
	if pane, _ := r.s.diffPane(80, 20); !strings.Contains(pane, "stops here") {
		t.Errorf("a capped diff has no note:\n%s", pane)
	}
}

func TestDiffErrorIsShownInThePane(t *testing.T) {
	r := newDiffRig(t, true)
	r.g.err = errors.New("git exploded")
	r.d(t)
	if pane, _ := r.s.diffPane(80, 20); !strings.Contains(pane, "Can't read the diff") || !strings.Contains(pane, "git exploded") {
		t.Errorf("the failure is not shown:\n%s", pane)
	}
}

func TestDiffWithoutAWorktreeDoesNothing(t *testing.T) {
	r := newDiffRig(t, false)
	r.d(t)
	if len(r.g.calls) != 0 {
		t.Errorf("git was asked: %v", r.g.calls)
	}
	if _, ok := r.s.diffPane(80, 20); ok {
		t.Error("a diff pane opened for an agent with no worktree")
	}
	if r.h.notice == "" {
		t.Error("D said nothing")
	}
}

func TestALateDiffAnswerIsDropped(t *testing.T) {
	r := newDiffRig(t, true)
	cmd, _ := r.s.HandleKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
	late := cmd()
	r.s.agents.Diff.Gen++ // another request (or a reset) happened meanwhile
	r.s.Update(late)
	if pane, _ := r.s.diffPane(80, 20); !strings.Contains(pane, "Reading the diff") {
		t.Errorf("an old answer replaced the wanted one:\n%s", pane)
	}
}

func TestDiffScrollIsKeptInsideTheText(t *testing.T) {
	r := newDiffRig(t, true)
	r.d(t)
	r.s.agents.Diff.Text = strings.Repeat("+line\n", 100)
	if !r.s.DiffScroll(5000) {
		t.Fatal("scroll was refused while the diff is shown")
	}
	pane, _ := r.s.diffPane(80, 10)
	if got := r.s.agents.Diff.Scroll; got > 110 || got == 0 {
		t.Errorf("scroll = %d, want it clamped to the text", got)
	}
	if lines := strings.Count(pane, "\n") + 1; lines != 10 {
		t.Errorf("the pane is %d lines, want 10", lines)
	}
	r.s.DiffScroll(-100000)
	if r.s.agents.Diff.Scroll != 0 {
		t.Error("scrolling up did not stop at the top")
	}
	r.d(t)
	r.d(t)
	r.d(t) // off again
	if r.s.DiffScroll(3) {
		t.Error("scroll was taken while no diff is shown")
	}
}
