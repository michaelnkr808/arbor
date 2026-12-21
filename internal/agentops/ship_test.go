package agentops

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/gitwork"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// addOrigin gives the rig's project folder a bare local remote called origin
// and returns the remote's folder.
func addOrigin(t *testing.T, r *foldRig) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "origin.git")
	git(t, r.repo, "init", "-q", "--bare", bare)
	git(t, r.repo, "remote", "add", "origin", bare)
	// A local bare repository stands in for the GitHub repository acme/app.
	shipRepoOf = func(url string) string {
		if url == bare {
			return "acme/app"
		}
		return ""
	}
	t.Cleanup(func() { shipRepoOf = gitwork.GitHubRepo })
	return bare
}

// fakeGH puts a gh on PATH that records its arguments and environment and
// prints a pull request address; what it reads on stdin (the body) goes to
// argsFile+".body". exit and stderr make it fail like a gh that is not
// logged in.
func fakeGH(t *testing.T, exit int, stderr string) (argsFile, envFile string) {
	t.Helper()
	dir := t.TempDir()
	argsFile, envFile = filepath.Join(dir, "args"), filepath.Join(dir, "env")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + argsFile + "\ncat > " + argsFile + ".body\nenv > " + envFile + "\n"
	if exit != 0 {
		script += "echo '" + stderr + "' >&2\nexit " + string(rune('0'+exit)) + "\n"
	} else {
		script += "echo https://example.test/pull/7\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile, envFile
}

// onlyGitOnPath makes a PATH that has git and nothing else (so no gh).
func onlyGitOnPath(t *testing.T) {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	if err := os.Symlink(gitBin, filepath.Join(dir, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

// ship presses P on the child and runs everything until the pane waits.
func (r *foldRig) ship(t *testing.T) {
	t.Helper()
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.BeginShip())
	if !r.st.AgentFoldOpen() || r.st.fold.Phase != foldReady || r.st.fold.Mode != modeShip {
		t.Fatalf("the P pane is not ready; notice %q", r.h.notice)
	}
}

func remoteRefs(t *testing.T, bare string) string {
	return git(t, bare, "for-each-ref", "--format=%(refname)")
}

func TestShipPaneShowsBranchMessageAndStatThenCommitsPushesAndOpensAPR(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-must-not-reach-gh")
	r := newFoldRig(t, true)
	bare := addOrigin(t, r)
	argsFile, envFile := fakeGH(t, 0, "")
	git(t, r.repo, "branch", "arbor/other", "main") // another arbor branch that must not be pushed
	mainTip := git(t, r.repo, "rev-parse", "main")
	r.ship(t)

	view := r.st.AgentFoldView()
	for _, want := range []string{
		"Branch arbor/child, pull request against main", "1 uncommitted files will be committed first",
		"Commit message and pull request description", "from a copy of its session", foldSummaryText,
		"Changes since the fork point: 1 files, +1 -0", "b.txt +1 -0",
		"pushes only that branch to origin (never forced)", "n cancels",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("pane lacks %q:\n%s", want, view)
		}
	}
	// nothing has been written before y
	if git(t, r.cwt, "status", "--porcelain") == "" || remoteRefs(t, bare) != "" {
		t.Error("the pane wrote something before y")
	}
	if len(r.h.stopCalls) != 0 || len(r.h.sends) != 0 {
		t.Errorf("stops %v sends %v", r.h.stopCalls, r.h.sends)
	}
	// e edits the message
	r.press(t, "e")
	if !strings.HasSuffix(r.st.fold.Summary, "(edited)") {
		t.Errorf("summary after e = %q", r.st.fold.Summary)
	}
	edited := r.st.fold.Summary

	t.Setenv("GIT_AUTHOR_NAME", "leak") // git variables must not reach gh
	r.press(t, "y")
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "https://example.test/pull/7") {
		t.Fatalf("pane open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	// commit: the pending file is on the branch, message = title + summary
	if git(t, r.cwt, "status", "--porcelain") != "" {
		t.Error("the worktree still has pending changes")
	}
	if got := git(t, r.repo, "log", "-1", "--format=%B", "arbor/child"); !strings.HasPrefix(got, "branch: add b\n\n"+edited) {
		t.Errorf("commit message = %q", got)
	}
	// push: that branch only, nothing else, and main on the remote is not made
	if refs := remoteRefs(t, bare); refs != "refs/heads/arbor/child" {
		t.Errorf("the remote got %q", refs)
	}
	if git(t, bare, "rev-parse", "arbor/child") != git(t, r.repo, "rev-parse", "arbor/child") {
		t.Error("the pushed tip is not the branch tip")
	}
	if git(t, r.repo, "rev-parse", "main") != mainTip {
		t.Error("main moved")
	}
	// gh: the exact arguments, and the stripped environment
	args, _ := os.ReadFile(argsFile)
	want := "pr\ncreate\n--repo\nacme/app\n--head\narbor/child\n--base\nmain\n--title\nbranch: add b\n--body-file\n-\n"
	if string(args) != want {
		t.Errorf("gh args = %q\nwant %q", args, want)
	}
	if body, _ := os.ReadFile(argsFile + ".body"); string(body) != edited {
		t.Errorf("gh body = %q, want %q", body, edited)
	}
	env, _ := os.ReadFile(envFile)
	for _, leak := range []string{"ANTHROPIC_API_KEY", "GIT_AUTHOR_NAME"} {
		if strings.Contains(string(env), leak) {
			t.Errorf("gh got %s", leak)
		}
	}
	// the agent, its worktree and its branch are untouched
	if !exists(r.cwt) || len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).Paused {
		t.Error("P changed the agent")
	}
}

func TestShipWithNoRemoteSaysSoAndStopsAfterTheCommit(t *testing.T) {
	r := newFoldRig(t, true)
	argsFile, _ := fakeGH(t, 0, "")
	r.ship(t)
	r.press(t, "y")
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "no remote named origin") ||
		!strings.Contains(r.h.notice, "committed on arbor/child") {
		t.Errorf("pane open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	if !strings.Contains(git(t, r.repo, "show", "--stat", "arbor/child"), "b.txt") {
		t.Error("the commit was not made")
	}
	if _, err := os.Stat(argsFile); err == nil {
		t.Error("gh ran without a push")
	}
}

func TestShipWithNoGHPushesThenSaysSo(t *testing.T) {
	r := newFoldRig(t, true)
	bare := addOrigin(t, r)
	r.ship(t)
	onlyGitOnPath(t)
	r.press(t, "y")
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "gh command is not installed") ||
		!strings.Contains(r.h.notice, "pushed") {
		t.Errorf("pane open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	if remoteRefs(t, bare) != "refs/heads/arbor/child" {
		t.Errorf("remote refs %q", remoteRefs(t, bare))
	}
}

func TestShipWithNoGHLoginSaysSo(t *testing.T) {
	r := newFoldRig(t, true)
	addOrigin(t, r)
	fakeGH(t, 1, "To get started with GitHub CLI, please run:  gh auth login")
	r.ship(t)
	r.press(t, "y")
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "gh is not logged in") {
		t.Errorf("pane open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}

func TestShipOtherGHFailureKeepsThePaneForAnotherTry(t *testing.T) {
	r := newFoldRig(t, true)
	addOrigin(t, r)
	fakeGH(t, 1, "a pull request for this branch already exists")
	r.ship(t)
	r.press(t, "y")
	if !r.st.AgentFoldOpen() || r.st.fold.Phase != foldReady || !strings.Contains(r.h.notice, "Pushed, but no pull request") {
		t.Errorf("pane open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}

// Regression: origin was a local folder (not GitHub). The push
// worked, but the pane stayed open, the bottom line still asked "Ship ...?
// y/n", the notice was cut inside origin's long path, and n then said
// "Nothing was changed" although the branch was pushed. Now the pane closes
// with a short line that says the branch was pushed.
func TestShipToAnOriginNotOnGitHubClosesAndSaysItPushed(t *testing.T) {
	r := newFoldRig(t, true)
	bare := addOrigin(t, r)
	shipRepoOf = func(string) string { return "" } // origin is a plain folder
	argsFile, _ := fakeGH(t, 0, "")
	r.ship(t)
	r.press(t, "y")
	if remoteRefs(t, bare) != "refs/heads/arbor/child" {
		t.Fatalf("not pushed: remote refs %q, notice %q", remoteRefs(t, bare), r.h.notice)
	}
	if r.st.AgentFoldOpen() || r.st.ConfirmHint() != "" {
		t.Errorf("the pane is still open after the push: hint %q", r.st.ConfirmHint())
	}
	n := r.h.notice
	if !strings.Contains(n, "Pushed arbor/child") || !strings.Contains(n, "not on GitHub") || strings.Contains(n, bare) {
		t.Errorf("notice %q", n)
	}
	if _, err := os.Stat(argsFile); err == nil {
		t.Error("gh ran for an origin that is not on GitHub")
	}
}

// A ship that pushed but got no pull request keeps the pane for another try;
// then neither the question nor n may claim nothing was changed.
func TestShipStoppedAfterThePushNeverSaysNothingChanged(t *testing.T) {
	r := newFoldRig(t, true)
	addOrigin(t, r)
	fakeGH(t, 1, "a pull request for this branch already exists")
	r.ship(t)
	r.press(t, "y")
	if !r.st.AgentFoldOpen() {
		t.Fatalf("the pane closed: %q", r.h.notice)
	}
	if h := r.st.ConfirmHint(); strings.HasPrefix(h, "Ship arbor/child? y/n") || !strings.Contains(h, "pushed arbor/child") {
		t.Errorf("the question after the push: %q", h)
	}
	r.press(t, "n")
	if r.st.AgentFoldOpen() || strings.Contains(r.h.notice, "Nothing was changed") || !strings.Contains(r.h.notice, "pushed arbor/child") {
		t.Errorf("n after the push: open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}

func TestShipNCancelsAndChangesNothing(t *testing.T) {
	r := newFoldRig(t, true)
	bare := addOrigin(t, r)
	before := git(t, r.repo, "rev-parse", "arbor/child")
	r.ship(t)
	r.press(t, "n")
	if r.st.AgentFoldOpen() || git(t, r.repo, "rev-parse", "arbor/child") != before || remoteRefs(t, bare) != "" {
		t.Error("n changed something")
	}
}

func TestShipWithoutASessionToCopyUsesAPlainEditableMessage(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.sources = nil // a paused agent's session may not be listed
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.BeginShip())
	if !r.st.AgentFoldOpen() || r.st.fold.Phase != foldReady || !strings.Contains(r.st.fold.Summary, "Changes from branch: add b on arbor/child") {
		t.Fatalf("no plain message: open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	if !strings.Contains(r.st.AgentFoldView(), "no summary was written") {
		t.Error("the pane does not say there is no summary")
	}
}

func TestShipRefusesWhatIsNotAnAgentWithAWorktree(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.cursor = tree.RootID
	if cmd := r.st.BeginShip(); cmd != nil || r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "own worktree") {
		t.Errorf("root: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}

// ---- pause ----

func (r *foldRig) pause(t *testing.T) {
	t.Helper()
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.PauseOrResume())
}

func TestPauseCommitsStopsThroughTheRecordedIdentityAndKeepsWorktreeAndBranch(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	if !r.st.AgentFoldOpen() || r.st.fold.Mode != modePause || r.st.fold.Phase != foldReady {
		t.Fatalf("no question: notice %q", r.h.notice)
	}
	view := r.st.AgentFoldView()
	for _, want := range []string{"Pause branch: add b?", `"arbor: pause"`, "stay exactly as they are", "y pauses"} {
		if !strings.Contains(view, want) {
			t.Errorf("pane lacks %q:\n%s", want, view)
		}
	}
	if len(r.h.stopCalls) != 0 || git(t, r.cwt, "status", "--porcelain") == "" {
		t.Error("the question changed something")
	}
	r.press(t, "y")
	if got := git(t, r.repo, "log", "-1", "--format=%s", "arbor/child"); got != "arbor: pause" {
		t.Errorf("tip = %q", got)
	}
	if git(t, r.cwt, "status", "--porcelain") != "" {
		t.Error("pending changes were not committed")
	}
	if len(r.h.stopCalls) != 1 || r.h.stopCalls[0] != "add-b %5 4242" {
		t.Errorf("stops = %v", r.h.stopCalls)
	}
	// the worktree (even the ignored file) and the branch stay
	if !exists(filepath.Join(r.cwt, "debug.log")) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("the worktree or branch was touched")
	}
	n := r.h.tree.Get(r.child.ID)
	if !n.Paused || n.ClaudeState != "paused" || n.Status != tree.StatusIdle || r.st.AgentFoldOpen() {
		t.Errorf("node = paused %v state %q status %v", n.Paused, n.ClaudeState, n.Status)
	}
	if !strings.Contains(r.h.notice, "Paused branch: add b") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestPauseSurvivesARestart(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	r.press(t, "y")
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, r.h.tree.State()); err != nil {
		t.Fatal(err)
	}
	st, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := tree.NewManagerFromState(st)
	if err != nil {
		t.Fatal(err)
	}
	n := m.Get(r.child.ID)
	if n == nil || !n.Paused || n.WorktreePath != r.cwt || n.WorktreeBranch != "arbor/child" || n.ResumeID != "sess-C1" {
		t.Fatalf("after a restart: %+v", n)
	}
	// and the poll that lists nothing does not end it
	r.h.tree = m
	polled(r.h)
	for i := 0; i < 5; i++ {
		r.st.SyncClaudeNodes(time.Now())
	}
	if n := m.Get(r.child.ID); n == nil || !n.Paused || n.Status == tree.StatusKilled {
		t.Errorf("a poll that does not list a paused agent ended it: %+v", n)
	}
}

func TestPauseWithARefusedIdentityStopsNothingAndDoesNotPause(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.stopErr = errors.New("that is not the agent Arbor started: pane %5 now runs another process")
	r.pause(t)
	r.press(t, "y")
	n := r.h.tree.Get(r.child.ID)
	if n.Paused || n.ClaudeState == "paused" || r.st.AgentFoldOpen() {
		t.Errorf("paused despite the refusal: %v %q", n.Paused, n.ClaudeState)
	}
	if !strings.Contains(r.h.notice, "Not paused") || !strings.Contains(r.h.notice, "not the agent Arbor started") ||
		!strings.Contains(r.h.notice, "nothing was stopped") {
		t.Errorf("notice = %q", r.h.notice)
	}
	if !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("worktree or branch touched")
	}
}

func TestPauseNCancelsAndAnAgentArborDidNotStartCannotBePaused(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	r.press(t, "n")
	if r.st.AgentFoldOpen() || len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).Paused ||
		git(t, r.cwt, "status", "--porcelain") == "" {
		t.Error("n changed something")
	}
	r.child.Process.TmuxPane = "" // no recorded identity
	r.pause(t)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "didn't start this agent") {
		t.Errorf("open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}

// ---- resume ----

func (r *foldRig) paused(t *testing.T) {
	t.Helper()
	r.pause(t)
	r.press(t, "y")
	if !r.h.tree.Get(r.child.ID).Paused {
		t.Fatalf("not paused: %q", r.h.notice)
	}
}

func TestResumeStartsTheSameSessionInTheSameFolderAndRecordsTheNewPane(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.pause(t) // w again: resume
	if len(r.h.resumes) != 1 {
		t.Fatalf("resumes = %v, notice %q", r.h.resumes, r.h.notice)
	}
	got := r.h.resumes[0]
	if got.Runtime != tree.RuntimeClaude || got.ID != "sess-C1" || got.Dir != r.cwt || got.Name != "add-b" {
		t.Errorf("resume = %+v, want the agent's own session sess-C1 (not a fork) in %s", got, r.cwt)
	}
	n := r.h.tree.Get(r.child.ID)
	// Its id is its tmux key until listed (restore.go startedAs): a node with
	// no id is not saved.
	if n.Paused || n.Process.TmuxPane != "%77" || n.Process.TmuxPID != 7777 || n.Process.TmuxSession != "add-b" || n.LiveKey != "tmux:add-b" || n.ClaudeID != "tmux:add-b" {
		t.Errorf("node after resume = %+v", n)
	}
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Resumed branch: add b") {
		t.Errorf("open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	// the work it did is still in the folder
	if !exists(filepath.Join(r.cwt, "b.txt")) {
		t.Error("b.txt is gone")
	}
}

// Regression: a w resume that lands under another name (the shell
// left in its pane was used since the stop) says where and why, as :close
// and :restart do; the skip-permissions its node records goes into the
// record of the resumed agent (noteResumed), so the next poll does not write
// it back as off.
func TestResumeSaysWhereItLandedAndKeepsSkip(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.SkipPermissions = true
	r.paused(t)
	r.h.startNotes = map[string]string{"add-b": "the shell left in its pane was used since the stop"}
	r.pause(t) // w again: resume
	if !strings.Contains(r.h.notice, "in its worktree as add-b (the shell left in its pane was used since the stop), continuing") {
		t.Errorf("notice %q", r.h.notice)
	}
	if len(r.h.notedSpecs) == 0 || !r.h.notedSpecs[len(r.h.notedSpecs)-1].Skip {
		t.Errorf("the resumed agent's record lost skip-permissions: %+v", r.h.notedSpecs)
	}
}

// Regression (plain z8): skip-permissions comes from the
// agent's own node, on every w pause and resume, and never from another
// agent's node that had the same name (an ended one, or one under name-2).
func TestResumePassesOnlyTheAgentsOwnSkip(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.SkipPermissions = true
	r.paused(t)
	for cycle := 1; cycle <= 3; cycle++ {
		if cycle > 1 {
			r.child.Paused = true // paused again (the pause itself is tested above)
		}
		r.pause(t) // w: resume
		if len(r.h.resumes) != cycle || !r.h.resumes[cycle-1].Skip {
			t.Fatalf("cycle %d: resumes = %+v (notice %q)", cycle, r.h.resumes, r.h.notice)
		}
	}
	// Another agent's node under the same name (and under name-2) with skip,
	// this one without: no skip.
	r2 := newFoldRig(t, true)
	for _, name := range []string{r2.child.Process.TmuxSession, r2.child.Process.TmuxSession + "-2"} {
		o, _ := r2.h.tree.AddAgentNode(tree.RootID, "old", tree.NodeAgent, "")
		o.Process.TmuxSession, o.SkipPermissions, o.Status = name, true, tree.StatusKilled
	}
	r2.paused(t)
	r2.pause(t)
	if len(r2.h.resumes) != 1 || r2.h.resumes[0].Skip {
		t.Fatalf("resumes = %+v: skip came from another agent's node", r2.h.resumes)
	}
}

// Paused before anyone spoke to it: the host starts it fresh, so w resumes
// it (no longer paused), says so, and sets the empty conversation id aside.
func TestResumeOfASilentAgentStartsFresh(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.resumeFresh = true
	r.pause(t) // w again: resume
	n := r.h.tree.Get(r.child.ID)
	if n.Paused || n.Process.TmuxPane != "%77" || n.ResumeID != "" || !slices.Contains(n.PrevResumeIDs, "sess-C1") {
		t.Errorf("node after resume = %+v", n)
	}
	if !strings.Contains(r.h.notice, "started fresh: it had no conversation to continue") ||
		!strings.Contains(r.h.notice, "in its worktree") || strings.Contains(r.h.notice, r.cwt) {
		t.Errorf("notice %q (the agent and its worktree, not the whole path)", r.h.notice)
	}
}

func TestResumePutsBackAFolderThatWasRemovedAtTheSamePath(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	git(t, r.repo, "worktree", "remove", "--force", r.cwt) // removed by hand
	if exists(r.cwt) {
		t.Fatal("the folder is still there")
	}
	r.pause(t)
	if len(r.h.resumes) != 1 || r.h.resumes[0].Dir != r.cwt {
		t.Fatalf("resumes = %v, notice %q", r.h.resumes, r.h.notice)
	}
	if !exists(filepath.Join(r.cwt, "b.txt")) || git(t, r.cwt, "branch", "--show-current") != "arbor/child" {
		t.Error("the folder was not put back from the branch")
	}
	if !strings.Contains(r.h.notice, "put back") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestResumeWithAStaleRegistrationSaysToPruneAndDoesNotPrune(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	if err := os.RemoveAll(r.cwt); err != nil { // deleted by hand: git still lists it
		t.Fatal(err)
	}
	r.pause(t)
	if len(r.h.resumes) != 0 || !r.h.tree.Get(r.child.ID).Paused ||
		!strings.Contains(r.h.notice, `git worktree prune`) || !strings.Contains(r.h.notice, r.repo) {
		t.Errorf("notice = %q", r.h.notice)
	}
	if !strings.Contains(git(t, r.repo, "worktree", "list"), "prunable") {
		t.Error("the stale registration is gone: Arbor pruned")
	}
	// after the owner prunes, w works
	git(t, r.repo, "worktree", "prune")
	r.pause(t)
	if len(r.h.resumes) != 1 || r.h.tree.Get(r.child.ID).Paused {
		t.Errorf("resumes %v notice %q", r.h.resumes, r.h.notice)
	}
}

// The review's scenario: Arbor's Codex agent ended and the owner started their
// own Codex in a session with the same name, in another folder. Pause must not
// read, save or stop anything of the owner's, and must not mark Arbor's agent
// paused.
func TestPauseNeverTakesAnotherAgentsSessionThatSharesTheTmuxName(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.AgentRuntime = tree.RuntimeCodex
	r.child.ClaudeID, r.child.LiveKey = "add-b", "codex:add-b"
	other := t.TempDir()
	for name, src := range map[string]SideSource{
		"other folder, other pane": {Fork: "owner-thread", Folder: other, ListedPane: "%99"},
		"other folder, same pane":  {Fork: "owner-thread", Folder: other, ListedPane: "%5"},
		"same folder, other pane":  {Fork: "owner-thread", Folder: r.cwt, ListedPane: "%99"},
		"nothing listed":           {},
	} {
		r.h.sources = map[string]SideSource{"codex:add-b": src}
		r.pause(t)
		n := r.h.tree.Get(r.child.ID)
		if r.st.AgentFoldOpen() || n.Paused || n.ResumeID != "" || len(r.h.stopCalls) != 0 ||
			!strings.Contains(r.h.notice, "can't confirm which running agent") {
			t.Errorf("%s: open %v paused %v resume id %q stops %v notice %q", name, r.st.AgentFoldOpen(), n.Paused, n.ResumeID, r.h.stopCalls, r.h.notice)
		}
		if git(t, r.cwt, "status", "--porcelain") == "" {
			t.Errorf("%s: something was committed", name)
		}
	}
}

func TestPauseSavesNothingWhenTheRecordedPaneWasNotWhatWasStopped(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.stopText = "had already ended (another agent now has its tmux name and was left alone)"
	r.pause(t)
	r.press(t, "y")
	n := r.h.tree.Get(r.child.ID)
	if n.Paused || n.ResumeID != "" || !strings.Contains(r.h.notice, "Not paused") {
		t.Errorf("paused %v resume id %q notice %q", n.Paused, n.ResumeID, r.h.notice)
	}
}

func TestResumeFailureLeavesItPaused(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.resumeErr = errors.New("tmux wasn't found on PATH, so an agent can't start")
	r.pause(t)
	n := r.h.tree.Get(r.child.ID)
	if !n.Paused || r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Not resumed") {
		t.Errorf("paused %v open %v notice %q", n.Paused, r.st.AgentFoldOpen(), r.h.notice)
	}
}

func TestResumeOfACodexAgentLetsTheHostFindTheThread(t *testing.T) {
	r := newFoldRig(t, true)
	r.child.AgentRuntime = tree.RuntimeCodex
	r.child.ClaudeID, r.child.LiveKey = "add-b", "codex:add-b"
	r.h.sources = map[string]SideSource{"codex:add-b": {Fork: "", Folder: r.cwt, ListedPane: "%5"}}
	r.child.ResumeID = "t-1"
	codexThread(t, codexHome(t), "t-1", r.cwt, time.Minute)
	r.paused(t)
	r.pause(t)
	if len(r.h.resumes) != 1 || r.h.resumes[0].Runtime != tree.RuntimeCodex || r.h.resumes[0].ID != "t-1" {
		t.Fatalf("resumes = %v notice %q", r.h.resumes, r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n.LiveKey != "codex:add-b" || n.Paused {
		t.Errorf("node = %+v", n)
	}
}

func TestPausedAgentCannotBeFoldedButCanBeShipped(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.cursor = r.child.ID
	if cmd := r.st.StartFold(); cmd != nil || !strings.Contains(r.h.notice, "paused") {
		t.Errorf("fold of a paused agent: notice %q", r.h.notice)
	}
	r.h.sources = nil
	drain(t, r.st, r.st.BeginShip())
	if !r.st.AgentFoldOpen() || r.st.fold.Mode != modeShip {
		t.Errorf("P on a paused agent: notice %q", r.h.notice)
	}
}

func TestPauseNeedsTheProgramsOwnSessionIdAndResumeNeedsItSaved(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.sources = map[string]SideSource{"claude:C1": {Folder: r.cwt, ListedPane: "%5"}} // listed, but no session id found
	r.pause(t)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "can't find this agent's session id") {
		t.Errorf("open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	// a node paused by an older build (no id saved) says so instead of guessing
	n := r.h.tree.Get(r.child.ID)
	n.Paused = true
	r.pause(t)
	if len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, "did not save this agent's session id") {
		t.Errorf("resumes %v notice %q", r.h.resumes, r.h.notice)
	}
}

func TestResumedAgentIsAdoptedByThePollNotDuplicated(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.pause(t) // resume
	before := len(r.h.tree.State().Nodes)
	// The resumed agent is listed under a new listing id, as its tmux session.
	polled(r.h, AgentEntry{Key: "claude:term-NEW", Runtime: tree.RuntimeClaude, ID: "term-NEW", Name: "add-b", TmuxName: "add-b", State: "idle"})
	r.st.SyncClaudeNodes(time.Now())
	n := r.h.tree.Get(r.child.ID)
	if len(r.h.tree.State().Nodes) != before || n.ClaudeID != "term-NEW" || n.LiveKey != "claude:term-NEW" || n.ClaudeState != "idle" {
		t.Errorf("nodes %d -> %d, node = id %q key %q state %q", before, len(r.h.tree.State().Nodes), n.ClaudeID, n.LiveKey, n.ClaudeState)
	}
}

func TestPausedAgentCountsAsNothingEvenIfTheListSaysItNeedsYou(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	r.press(t, "y")
	polled(r.h, AgentEntry{Key: "claude:C1", Runtime: tree.RuntimeClaude, ID: "C1", Name: "x", State: "needs-you"})
	r.st.SyncClaudeNodes(time.Now())
	n := r.h.tree.Get(r.child.ID)
	if n.ClaudeState != "paused" || n.Status != tree.StatusIdle {
		t.Errorf("a paused agent followed the poll: state %q status %v", n.ClaudeState, n.Status)
	}
}

// savedAgain saves the tree and loads it back, as a project switch and a later
// open do.
func savedAgain(t *testing.T, h *fakeHost) *tree.TreeState {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, h.tree.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

// w on a paused agent: the node is written to the session file before the list
// shows the agent again (a project switched in between used to lose it), and
// the Agents view's record of the agents Arbor started follows it to the name
// it runs as now (so its skip and identity survive the next pause and resume).
func TestAResumedAgentIsSavedAndItsRecordFollowsIt(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.tree.Get(r.child.ID).AgentRole = "worker-role"
	r.pause(t) // w again: resume
	got := savedAgain(t, r.h).Nodes[r.child.ID]
	if got == nil || got.Process.TmuxSession != "add-b" || got.Process.TmuxPID != 7777 || got.ResumeID != "sess-C1" || got.Paused {
		t.Fatalf("saved node = %+v", got)
	}
	if len(r.h.noted) != 1 || r.h.noted[0].Pane.Session != "add-b" || r.h.noted[0].Pane.First.PID != 7777 {
		t.Errorf("the Agents view was told %+v", r.h.noted)
	}
}

// w right after :close: the new conversation's id comes with the next poll
// (case "pause right after close" in agent-tracking.md, TestPauseRightAfterClose). The question is asked at once;
// y before that poll says so and stops nothing, y after it pauses the agent
// with its new conversation's id.
func TestPauseRightAfterACloseReadsTheNewConversationWhenAnswered(t *testing.T) {
	r := newFoldRig(t, true)
	n := r.h.tree.Get(r.child.ID)
	n.ResumeID = "" // :close started a new conversation: its id comes with the next poll
	n.ClaudeID, n.LiveKey = "tmux:"+n.Process.TmuxSession, "tmux:"+n.Process.TmuxSession
	r.pause(t)
	if !r.st.AgentFoldOpen() || r.st.fold.Mode != modePause || r.st.fold.Phase != foldReady {
		t.Fatalf("no question right after the start: notice %q", r.h.notice)
	}
	r.press(t, "y")
	if len(r.h.stopCalls) != 0 || !strings.Contains(r.h.notice, "can't find this agent's session id yet") {
		t.Fatalf("y before the poll: stops %v notice %q", r.h.stopCalls, r.h.notice)
	}
	n.ResumeID = "conv-new" // the poll read it
	r.press(t, "y")
	if len(r.h.stopCalls) != 1 || !n.Paused || n.ResumeID != "conv-new" {
		t.Errorf("y after the poll: stops %v paused %v resume %q notice %q", r.h.stopCalls, n.Paused, n.ResumeID, r.h.notice)
	}
}

var liveClosingRe = regexp.MustCompile(`(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\b:?\s+(?:(?:[\w.-]+/[\w.-]+)?#[0-9]+|https://github\.com/[\w.-]+/[\w.-]+/issues/[0-9]+)`)

func TestShipCommitMessageCannotCloseAnIssueOrMentionAPerson(t *testing.T) {
	r := newFoldRig(t, true)
	addOrigin(t, r)
	fakeGH(t, 0, "")
	r.ship(t)
	summary := "Fixes #12 and closed acme/app#3, resolves https://github.com/acme/app/issues/4.\ncc @octocat\n\n```\nfixes #9\n```"
	r.st.fold.Summary = summary
	r.press(t, "y")
	got := git(t, r.repo, "log", "-1", "--format=%B", "arbor/child")
	if !strings.HasPrefix(strings.ReplaceAll(got, "\xe2\x80\x8b", ""), "branch: add b\n\n"+summary) {
		t.Errorf("the message reads differently: %q", got)
	}
	if liveClosingRe.MatchString(got) || regexp.MustCompile("@[A-Za-z0-9]").MatchString(got) {
		t.Errorf("the commit message can still close an issue or mention someone: %q", got)
	}
}
