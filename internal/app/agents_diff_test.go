package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// These tests run the whole program with the fake tmux and a throwaway git
// repo (never the owner's Arbor home): D on an agent that has its own worktree
// cycles the right pane through the diffs.

func diffGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func putFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// diffEnv is a desk whose first agent works in a real worktree. The parent's
// work before the fork is the commit "parent.txt" (the fork point); the agent
// then edited tracked.txt without committing and made an untracked new.go.
type diffEnv struct {
	*previewEnv
	node *tree.Node // the agent node that has the worktree
	wt   string
}

func newDiffEnv(t *testing.T) *diffEnv {
	t.Helper()
	e := &diffEnv{previewEnv: newPreviewEnv(t)}
	e.answerable(t)
	home := e.ws.Home()
	repo := realDir(t)
	diffGit(t, repo, "init", "-q", "-b", "main")
	diffGit(t, repo, "config", "user.name", "T")
	diffGit(t, repo, "config", "user.email", "t@example.com")
	putFile(t, filepath.Join(repo, "tracked.txt"), "one\ntwo\nthree\n")
	diffGit(t, repo, "add", "-A")
	diffGit(t, repo, "commit", "-q", "-m", "init")
	g, err := gitwork.New(home)
	if err != nil {
		t.Fatal(err)
	}
	wt, branch, err := g.CreateWorktree(context.Background(), repo, "p1", "d1", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	e.wt = wt
	putFile(t, filepath.Join(wt, "parent.txt"), "from the parent before the fork\n")
	diffGit(t, wt, "add", "-A")
	diffGit(t, wt, "config", "user.name", "T")
	diffGit(t, wt, "config", "user.email", "t@example.com")
	diffGit(t, wt, "commit", "-q", "-m", "parent work")
	fork := diffGit(t, wt, "rev-parse", "HEAD")
	putFile(t, filepath.Join(wt, "tracked.txt"), "one\nTWO changed\nthree\n") // uncommitted edit (a different size, so git's same-second stat check can't hide it)
	putFile(t, filepath.Join(wt, "new.go"), "package agentmade\n")            // untracked file
	e.node = treeNode(t, e.m, "arbor-live-one")
	e.node.BranchKind, e.node.WorktreePath, e.node.WorktreeBranch = tree.BranchAgent, wt, branch
	e.node.BaseBranch, e.node.ForkPoint = "main", fork
	return e
}

// D presses D and delivers the diff read, like Bubbletea would.
func (e *diffEnv) D() {
	e.key("D")
}

func (e *diffEnv) view() string { return ansi.Strip(e.m.View()) }

func TestDForkPointThenBaseThenNormalInTheTree(t *testing.T) {
	e := newDiffEnv(t)
	e.pick(t, "arbor-live-one")
	normal := e.view()
	if strings.Contains(normal, "changed file") {
		t.Fatalf("the diff is shown before D:\n%s", normal)
	}

	e.D() // against the fork point: only what the agent did itself, uncommitted work included
	v := e.view()
	for _, want := range []string{"fork point", "tracked.txt", "new.go", "+TWO changed", "-two", "+package agentmade"} {
		if !strings.Contains(v, want) {
			t.Errorf("fork-point diff lacks %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "parent.txt") {
		t.Errorf("fork-point diff shows the parent's earlier work:\n%s", v)
	}

	e.D() // against the base branch: everything that would land
	v = e.view()
	for _, want := range []string{"base branch (main)", "parent.txt", "+from the parent before the fork", "tracked.txt", "new.go"} {
		if !strings.Contains(v, want) {
			t.Errorf("base diff lacks %q:\n%s", want, v)
		}
	}

	e.D() // back to the normal pane
	if v = e.view(); strings.Contains(v, "changed file") || strings.Contains(v, "against the") {
		t.Errorf("the third D did not bring the normal pane back:\n%s", v)
	}
}

func TestDWorksTheSameInTheAgentsView(t *testing.T) {
	e := newDiffEnv(t)
	e.pick(t, "arbor-live-one")
	e.D()
	v := e.view()
	if !strings.Contains(v, "fork point") || !strings.Contains(v, "+TWO changed") {
		t.Fatalf("the Agents view did not show the diff:\n%s", v)
	}
	e.key("j") // another agent: its pane is the normal one
	if v = e.view(); strings.Contains(v, "against the fork point") {
		t.Errorf("a diff stayed on after moving to another agent:\n%s", v)
	}
}

func TestDOnAnAgentWithoutAWorktreeDoesNothing(t *testing.T) {
	e := newDiffEnv(t)
	e.pick(t, "arbor-live-two")
	before := e.view()
	e.D()
	if e.m.notice == "" {
		t.Error("D on an agent without a worktree said nothing")
	}
	if after := e.view(); strings.Contains(after, "changed file") || strings.Contains(after, "against the") {
		t.Errorf("a diff opened for an agent without a worktree:\n%s", after)
	} else if !strings.Contains(after, "arbor-live-two") || before == "" {
		t.Errorf("the normal pane went away:\n%s", after)
	}
	// The same in the Agents view.
	e.pick(t, "arbor-live-two")
	e.D()
	if v := e.view(); strings.Contains(v, "against the") {
		t.Errorf("a diff opened in the Agents view for an agent without a worktree:\n%s", v)
	}
}

func TestBigDiffShowsTheCapNoteAndScrolls(t *testing.T) {
	e := newDiffEnv(t)
	putFile(t, filepath.Join(e.wt, "big.txt"), strings.Repeat("line of text\n", 30000)) // well over the cap
	e.pick(t, "arbor-live-one")
	e.D()
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	top := e.view()
	if strings.Contains(top, ui.DiffCapNote[:30]) {
		t.Fatalf("the cap note is on screen before scrolling:\n%s", top)
	}
	if !strings.Contains(top, "big.txt") {
		t.Fatalf("the file list lacks big.txt:\n%s", top)
	}
	// Shift+Down and the wheel scroll the diff, not another pane; far enough reaches the note.
	for i := 0; i < 20000; i++ {
		send(e.m, tea.KeyMsg{Type: tea.KeyShiftDown})
		if i%2000 == 1999 && strings.Contains(e.view(), ui.DiffCapNote[:30]) {
			break
		}
	}
	if v := e.view(); !strings.Contains(v, ui.DiffCapNote[:30]) {
		t.Fatalf("the cap note is missing at the end of a capped diff:\n%s", v)
	}
	// Up again goes back toward the top.
	for i := 0; i < 20000; i++ {
		send(e.m, tea.MouseMsg{X: 70, Y: 5, Action: tea.MouseActionPress, Button: tea.MouseButtonWheelUp, Type: tea.MouseWheelUp})
	}
	if v := e.view(); !strings.Contains(v, "big.txt") || strings.Contains(v, ui.DiffCapNote[:30]) {
		t.Errorf("the wheel did not scroll back to the top:\n%s", v)
	}
}

func TestDiffScrollsInTheAgentsViewToo(t *testing.T) {
	e := newDiffEnv(t)
	putFile(t, filepath.Join(e.wt, "long.txt"), strings.Repeat("some line\n", 200))
	e.pick(t, "arbor-live-one")
	e.D()
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	before := e.view()
	send(e.m, tea.KeyMsg{Type: tea.KeyShiftDown})
	if after := e.view(); after == before {
		t.Error("Shift+Down did not scroll the diff in the Agents view")
	}
}

func TestDIsNotAVimMotion(t *testing.T) {
	var s motionState
	if res := s.feed("D", false); res.consumed {
		t.Error("vim mode takes D, so the diff key would never reach the view")
	}
	e := newDiffEnv(t) // vim mode is on in this model
	e.pick(t, "arbor-live-one")
	e.D()
	if !strings.Contains(e.view(), "fork point") {
		t.Error("D does not reach the diff with vim mode on")
	}
}

// The 80x24 capture the plan asks for. Run with -v to see it.
func TestCaptureDiffAt80x24(t *testing.T) {
	e := newDiffEnv(t)
	send(e.m, tea.WindowSizeMsg{Width: 80, Height: 24})
	e.pick(t, "arbor-live-one")
	e.D()
	v := e.view()
	t.Logf("80x24 Agents view, diff against the fork point:\n%s", v)
	lines := strings.Split(v, "\n")
	if len(lines) > 24 {
		t.Errorf("the screen is %d lines tall", len(lines))
	}
	for i, l := range lines {
		if ansi.StringWidth(l) > 80 {
			t.Errorf("line %d is wider than 80: %q", i, l)
		}
	}
}
