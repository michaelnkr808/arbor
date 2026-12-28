package agentops

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

func madeFoldRig(t *testing.T) (r *foldRig, home string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GROK_HOME", home)
	bin := t.TempDir()
	if err := testkit.InstallFakeGrok(bin, home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	r = newFoldRig(t, true)
	g, err := gitwork.New(r.home)
	if err != nil {
		t.Fatal(err)
	}
	tip := git(t, r.repo, "rev-parse", "main")
	at := filepath.Join(home, "worktrees", "part", "made-one")
	git(t, r.repo, "worktree", "add", "-q", "--detach", at, tip)
	path, branch, err := g.TakeMade(t.Context(), r.repo, r.repo, at, "made-one", tip)
	if err != nil {
		t.Fatal(err)
	}
	k, n := programs.ByID(programs.IDGrok), r.child
	n.AgentRuntime, n.ResumeID, n.ClaudeID, n.LiveKey = k.Runtime, namedID(t, k), "add-b", k.RowKey("add-b")
	n.WorktreePath, n.WorktreeBranch, n.ForkPoint = path, branch, tip
	r.cwt = path
	r.h.sources = map[string]SideSource{n.LiveKey: {Folder: path, ListedPane: "%5"}}
	r.st.host = &showingHost{quittingHost: &quittingHost{fakeHost: r.h}, id: n.ResumeID}
	write(t, filepath.Join(path, "b.txt"), "hello\n")
	return r, home
}

func TestAnAgentInAWorktreeItsProgramMadeIsPausedAndBroughtBackThere(t *testing.T) {
	r, _ := madeFoldRig(t)
	r.paused(t)
	if got := git(t, r.repo, "show", "arbor/made-one:b.txt"); got != "hello" {
		t.Errorf("the pause committed %q", got)
	}
	r.st.host.(*showingHost).id, r.st.host.(*showingHost).why = "", "a paused agent has no screen"
	r.pause(t)
	if want := []resumeCall{{r.child.AgentRuntime, r.child.ResumeID, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
}

func TestAPausedAgentWhoseMadeWorktreeIsGoneSaysWhoCanPutItBack(t *testing.T) {
	r, _ := madeFoldRig(t)
	r.paused(t)
	git(t, r.repo, "worktree", "remove", "--force", r.cwt)
	r.pause(t)
	if len(r.h.resumes) != 0 || !strings.Contains(r.h.notice+r.st.AgentFoldView(), "only the program that makes such a worktree can put it back") || exists(r.cwt) {
		t.Errorf("resumes %v, notice %q, folder there %v", r.h.resumes, r.h.notice, exists(r.cwt))
	}
}

func TestDeletingAnAgentInAMadeWorktreeKeepsFolderAndBranch(t *testing.T) {
	r, _ := madeFoldRig(t)
	r.h.cursor = r.child.ID
	r.askDelete(t)
	r.answerDelete(t, "y")
	if !exists(filepath.Join(r.cwt, "b.txt")) || !branchExists(t, r.repo, "arbor/made-one") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestShippingWorksFromAMadeWorktree(t *testing.T) {
	r, _ := madeFoldRig(t)
	bare := addOrigin(t, r)
	r.ship(t)
	r.press(t, "y")
	if !strings.Contains(remoteRefs(t, bare), "refs/heads/arbor/made-one") {
		t.Errorf("pushed %q, notice %q\n%s", remoteRefs(t, bare), r.h.notice, r.st.AgentFoldView())
	}
}

func TestTheSameRuleOfAFoldTakesOnlyTheRecordedMadeWorktree(t *testing.T) {
	r, home := madeFoldRig(t)
	id := r.h.Project().ID
	if err := checkOwnWorktree(r.home, id, r.repo, r.cwt, "arbor/made-one"); err != nil {
		t.Fatal(err)
	}
	tip := git(t, r.repo, "rev-parse", "main")
	add := func(repo string, more ...string) string {
		git(t, repo, append([]string{"worktree", "add", "-q"}, append(more, tip)...)...)
		return more[len(more)-1]
	}
	byHand := add(r.repo, "--detach", filepath.Join(home, "worktrees", "part", "by-hand"))
	theirs := add(r.repo, "-b", "their-work", filepath.Join(home, "worktrees", "part", "their-work"))
	aside := add(r.repo, "-b", "arbor/aside", filepath.Join(home, "sessions", "part", "aside"))
	link := filepath.Join(home, "worktrees", "part", "linked")
	if err := os.Symlink(r.cwt, link); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other")
	git(t, r.repo, "clone", "-q", r.repo, other)
	strange := add(other, "-b", "arbor/strange", filepath.Join(home, "worktrees", "part", "strange"))
	for what, c := range map[string]struct{ path, branch string }{
		"made by the person":     {byHand, "arbor/by-hand"},
		"on the person's branch": {theirs, "arbor/their-work"},
		"elsewhere in its home":  {aside, "arbor/aside"},
		"a symlink":              {link, "arbor/made-one"},
		"another repo's":         {strange, "arbor/strange"},
		"a .. path":              {home + "/worktrees/part/x/../made-one", "arbor/made-one"},
		"another branch":         {r.cwt, "arbor/child"},
		"no branch of Arbor's":   {r.cwt, "made-one"},
		"the project":            {r.repo, "arbor/made-one"},
	} {
		if err := checkOwnWorktree(r.home, id, r.repo, c.path, c.branch); err == nil {
			t.Errorf("%s was accepted", what)
		}
		if err := checkOwnWorktreePath(r.home, id, r.repo, c.path, c.branch); err == nil {
			t.Errorf("%s was accepted by its path", what)
		}
	}
}

func TestCleaningUpAMadeWorktreeAsksTheProgramThatMadeIt(t *testing.T) {
	r, home := madeFoldRig(t)
	g, err := gitwork.New(r.home)
	if err != nil {
		t.Fatal(err)
	}
	plan := foldPlan{ChildID: r.child.ID, RepoDir: r.repo, Worktree: r.cwt, Branch: "arbor/made-one", TargetDir: r.repo, TargetBranch: "main", Session: "add-b", Pane: "%5", PID: 4242}
	out := cleanupFolder(t.Context(), g, r.st.host, plan)
	if out.Removed || len(out.Left) == 0 || !strings.Contains(out.Left[0], "uncommitted or untracked files") || !exists(r.cwt) {
		t.Fatalf("with unsaved work: %+v", out)
	}
	git(t, r.cwt, "add", "-A")
	git(t, r.cwt, "commit", "-q", "-m", "b")
	git(t, r.repo, "merge", "-q", "--ff-only", "arbor/made-one")
	out = cleanupFolder(t.Context(), g, r.st.host, plan)
	calls, _ := os.ReadFile(filepath.Join(home, "calls.log"))
	if !out.Removed || len(out.Left) != 0 || exists(r.cwt) || string(calls) != "worktree rm made-one\n" {
		t.Errorf("%+v, grok ran %q", out, calls)
	}
}

func TestRestartBringsTheAgentBackInItsMadeWorktree(t *testing.T) {
	r, _ := madeFoldRig(t)
	k := programs.ByID(programs.IDGrok)
	r.h.restartRows = []RestartRow{namedRow(r, k)}
	r.beginRestart(t)
	r.press(t, "y")
	if want := []resumeCall{{k.Runtime, r.child.ResumeID, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
	if n := r.child; n.WorktreePath != r.cwt || n.WorktreeBranch != "arbor/made-one" {
		t.Errorf("record %q %q", n.WorktreePath, n.WorktreeBranch)
	}
}

func TestRestartSaysWhichBranchAMadeWorktreeIsOnInstead(t *testing.T) {
	r, _ := madeFoldRig(t)
	git(t, r.cwt, "switch", "-q", "-c", "their-idea")
	run := r.st.planRestart([]RestartRow{namedRow(r, programs.ByID(programs.IDGrok))})
	if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.HasPrefix(run.Skipped[0].Why, "the worktree is on the branch their-idea, not on arbor/made-one") {
		t.Errorf("items %v skipped %+v", run.Items, run.Skipped)
	}
}
