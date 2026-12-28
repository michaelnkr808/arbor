package app

import (
	"context"
	"os"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
)

type copyGit struct{}

func (copyGit) Snapshot(context.Context, string, string) (*gitwork.SnapshotResult, error) {
	return &gitwork.SnapshotResult{Commit: "snap123"}, nil
}
func (g copyGit) SnapshotRepo(ctx context.Context, dir, name string) (*gitwork.SnapshotResult, error) {
	return g.Snapshot(ctx, dir, name)
}
func (copyGit) RepoRoot(_ context.Context, dir string) (string, error) { return dir, nil }
func (copyGit) UniqueSlug(_ context.Context, _, _, want string) (string, error) {
	return want, nil
}
func (copyGit) CreateWorktree(_ context.Context, _, _, slug, _ string) (string, string, error) {
	return "/home/worktrees/p1/" + slug, "arbor/" + slug, nil
}
func (copyGit) RemoveWorktree(context.Context, string, string, gitwork.RemoveReason) error {
	return nil
}
func (copyGit) DeleteUnstartedBranch(context.Context, string, string, string) error { return nil }
func (copyGit) UntrackedSize(context.Context, string) (int64, error)                { return 0, nil }

func (copyGit) UniqueMadeSlug(_ context.Context, _, _, want string, _ programs.Kind) (string, error) {
	return want, nil
}
func (copyGit) TakeMade(_ context.Context, _, _, path, slug, _ string) (string, string, error) {
	return path, "arbor/" + slug, nil
}
func (copyGit) FindMade(context.Context, string, string, programs.Kind) (string, error) {
	return "", nil
}

type branchShown struct {
	*deskEnv
	name, own, next      string
	showOwn, showNext    func()
	cannotTell           func()
	atCopy               func()
	listCopy             func(pid int)
	copied               []string
	refused, cannotWords string
}

func (b *branchShown) press(t *testing.T) {
	t.Helper()
	standInOnPath(t, "grok")
	standInOnPath(t, "opencode")
	b.m.agents.SetBranchOps(copyGit{}, func(_ context.Context, o tmuxdesk.StartOptions) (tmuxdesk.Started, error) {
		if b.atCopy != nil {
			b.atCopy()
		}
		if o.Fork.Still == nil {
			t.Error("nothing is asked right before the copy")
		} else if b.refused = o.Fork.Still(); b.refused != "" {
			return tmuxdesk.Started{}, tmuxdesk.NothingStarted(context.Canceled)
		}
		b.copied = append(b.copied, o.Fork.From)
		if b.listCopy != nil {
			b.listCopy(77001)
		}
		return tmuxdesk.Started{Name: o.Name, Pane: "%77", PID: 77001}, nil
	})
	selectAgent(t, b.m, b.name)
	b.m.notice = ""
	drain(b.m, pressCmd(b.m, "b"))
}

func (b *branchShown) enter(text string) {
	b.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	_, cmd := b.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	drain(b.m, cmd)
}

func eachShownBranch(t *testing.T, run func(t *testing.T, b *branchShown)) {
	t.Run("grok", func(t *testing.T) {
		c := newGKCloseEnv(t)
		const next = "febb48c0-17a1-44a6-95af-e897d22e9a3c"
		pid := agentNamed(c.m.tree, c.name).Process.TmuxPID
		show := func(title string) func() {
			return func() {
				grokHasOpen(t, c.m.userHome, pid, map[string]string{gkOldID: "Say apple", next: "Say pear"})
				setCapture(t, gkScreen(t, "turn-finished")+"\n"+title+" - grok\n")
			}
		}
		listCopy := func(copied int) {
			c.procs[copied] = 1
			row := `[{"session_id":"019b1a2c-0000-7000-8000-00000000000a","pid":` + strconv.Itoa(copied) + `,"cwd":"/made/go"}]`
			if err := os.WriteFile(tokens.GrokOpenFile(c.m.userHome), []byte(row), 0o600); err != nil {
				t.Error(err)
			}
		}
		run(t, &branchShown{deskEnv: c.deskEnv, listCopy: listCopy, name: c.name, own: gkOldID, next: next, showOwn: show("Say apple"), showNext: show("Say pear"), cannotTell: show("Say plum"),
			cannotWords: "Arbor can't tell which Grok Build session is this agent's: "})
	})
	t.Run("opencode", func(t *testing.T) {
		c, next := ocShownEnv(t)
		n, own := c.node(t), "ses_"+strings.Repeat("C", 26)
		n.ResumeID, n.WorktreePath = own, "/work/new"
		show := func(title string) func() {
			return func() { c.setPanes(ocPaneLineIn(c.name, "%1", "/work/new"), "%1\tOC | "+title) }
		}
		run(t, &branchShown{deskEnv: c.deskEnv, name: c.name, own: own, next: next, showOwn: show("Fix the login page"), showNext: show("Add the missing tests"), cannotTell: show("No such session"),
			cannotWords: "Arbor can't tell which OpenCode session is this agent's: "})
	})
}

func TestBCopiesTheSessionOnTheScreenAfterNew(t *testing.T) {
	eachShownBranch(t, func(t *testing.T, b *branchShown) {
		b.showNext()
		b.press(t)
		b.enter("go")
		if len(b.copied) != 1 || b.copied[0] != b.next {
			t.Errorf("copied %q, want %q; notice %q", b.copied, b.next, b.m.notice)
		}
	})
}

func TestBCopiesNothingWhenTheAgentMovesToAnotherSessionAfterIt(t *testing.T) {
	eachShownBranch(t, func(t *testing.T, b *branchShown) {
		b.showOwn()
		b.press(t)
		b.showNext()
		b.enter("go")
		if len(b.copied) != 0 || !strings.Contains(b.m.notice, b.cannotWords+"its screen showed session "+b.own+" when you pressed b and shows "+b.next+" now") {
			t.Errorf("copied %q, notice %q", b.copied, b.m.notice)
		}
	})
}

func TestBCopiesNothingWhenTheAgentMovesOnRightBeforeTheCopy(t *testing.T) {
	eachShownBranch(t, func(t *testing.T, b *branchShown) {
		b.showOwn()
		b.atCopy = b.showNext
		b.press(t)
		b.enter("go")
		if len(b.copied) != 0 || !strings.HasPrefix(b.refused, b.cannotWords) {
			t.Errorf("copied %q, refused %q, notice %q", b.copied, b.refused, b.m.notice)
		}
	})
}

func TestBOpensNoQuestionWhenArborCannotTellWhichSessionIsShown(t *testing.T) {
	eachShownBranch(t, func(t *testing.T, b *branchShown) {
		b.cannotTell()
		b.press(t)
		if b.m.agents.BranchProject() != "" || len(b.copied) != 0 || !strings.Contains(b.m.notice, b.cannotWords) {
			t.Errorf("notice %q", b.m.notice)
		}
	})
}
