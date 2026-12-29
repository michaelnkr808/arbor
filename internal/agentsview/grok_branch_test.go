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

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tokens"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const gkNamed = "6f1e2d3c-1111-4abc-8def-0123456789ab"

func gkParent(t *testing.T, r *branchRig, pane string) {
	t.Helper()
	p, err := r.h.tree.AddAgentNode(tree.RootID, "gk1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	p.Kept, p.BaseBranch, p.AgentRuntime, p.ClaudeID, p.ResumeID = true, "main", "grok", "gk1", gkNamed
	p.Process.TmuxSession, p.AgentModel, p.AgentEffort, p.AgentRole = "gk1", "grok-4.7", "high", "Gx"
	r.s.agents.BasicPanes = []CodexPane{{Name: "gk1", Path: r.alpha.Path, PaneID: pane, Runtime: "grok"}}
	r.parent = p
}

func gkBranchRig(t *testing.T) *branchRig {
	t.Helper()
	t.Setenv("GROK_HOME", t.TempDir())
	grokOnPath(t, true)
	r := newBranchRig(t, tree.RuntimeClaude)
	gkParent(t, r, "%2")
	return r
}

type gkLive struct {
	*branchRig
	home, tip string
	socket    string
	run       func(...string) string
	parentPID string
}

func gkGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func gkAllGone(t *testing.T, dir string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if out, err := exec.Command("ps", "-A", "-ww", "-o", "args=").Output(); err == nil && !strings.Contains(string(out), dir) {
			return
		}
	}
	t.Errorf("a stand-in in %s still runs", dir)
}

func newGKLive(t *testing.T, mode string) *gkLive {
	t.Helper()
	t.Setenv("TMUX", "")
	t.Setenv("TMUX_PANE", "")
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
	r := newBranchRig(t, tree.RuntimeClaude)
	repo := r.alpha.Path
	gkGit(t, repo, "init", "-q", "-b", "main")
	for _, text := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte(text+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gkGit(t, repo, "add", "-A")
		gkGit(t, repo, "commit", "-q", "-m", text)
	}
	t.Cleanup(func() { gkAllGone(t, bin) })
	_, socket, run := wTmux(t)
	desk := tmuxdesk.New()
	desk.Socket = socket
	r.s.EnableDesk(desk)
	r.s.SetBranchOps(nil, nil)
	pane := run("new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "gk1", "-c", repo, "-x", "150", "-y", "50", filepath.Join(bin, "grok"), "--session-id", gkNamed)
	g := &gkLive{branchRig: r, home: home, socket: socket, run: run, tip: gkGit(t, repo, "rev-parse", "HEAD"), parentPID: run("display-message", "-p", "-t", pane, "#{pane_pid}")}
	g.waitFor(t, "the parent", func() bool { return len(g.open(t)) == 1 })
	gkParent(t, r, pane)
	if err := testkit.FakeGrokDoes(home, mode); err != nil {
		t.Fatal(err)
	}
	oldWait, oldRest := copyWait, firstRestWait
	copyWait, firstRestWait = 15*time.Second, 20*time.Second
	if mode == "never-listed" || mode == "parents-folder" {
		copyWait = 3 * time.Second
	}
	t.Cleanup(func() { copyWait, firstRestWait = oldWait, oldRest })
	return g
}

func (g *gkLive) waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s did not come", what)
		}
	}
}

func (g *gkLive) open(t *testing.T) []tokens.GrokOpen {
	t.Helper()
	open, err := tokens.GrokOpenIn(g.h.home, func(int) bool { return true })
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return open
}

func (g *gkLive) start(t *testing.T, instruction string) AgentStartedMsg {
	t.Helper()
	g.ask(t)
	cmd := g.s.AcceptBranchInstruction(instruction)
	for step := 0; cmd != nil && step < 4; step++ {
		msg := cmd()
		if started, ok := msg.(AgentStartedMsg); ok {
			return started
		}
		cmd, _ = g.s.Update(msg)
	}
	t.Fatalf("no start; notice %q", g.h.notice)
	return AgentStartedMsg{}
}

func (g *gkLive) sessions() string {
	return strings.Join(strings.Fields(g.run("list-sessions", "-F", "#{session_name}")), " ")
}

func (g *gkLive) parentUntouched(t *testing.T) {
	t.Helper()
	if pid := g.run("list-panes", "-t", "=gk1:", "-F", "#{pane_pid} #{pane_dead}"); pid != g.parentPID+" 0" || g.parent.ResumeID != gkNamed {
		t.Errorf("the parent runs as %q in %q, was %q", pid, g.parent.ResumeID, g.parentPID)
	}
	if st := gkGit(t, g.alpha.Path, "status", "--porcelain"); st != "" {
		t.Errorf("the parent's folder: %q", st)
	}
}

func TestAGrokBuildAgentBranchesWithNoSessionIDOfArbors(t *testing.T) {
	g := newGKLive(t, "")
	msg := g.start(t, "try the other way")
	if msg.Err != nil || msg.Wt == nil {
		t.Fatalf("%v, note %q", msg.Err, msg.PickNote)
	}
	want := filepath.Join(g.home, "worktrees", "of-"+filepath.Base(g.alpha.Path), "try-the-other-way")
	if msg.Wt.Path != want || msg.Wt.Branch != "arbor/try-the-other-way" || msg.FirstMessage != "try the other way" {
		t.Errorf("worktree %+v, first message %q", msg.Wt, msg.FirstMessage)
	}
	if on := gkGit(t, want, "symbolic-ref", "--short", "HEAD"); on != "arbor/try-the-other-way" {
		t.Errorf("on %q", on)
	}
	if at := gkGit(t, want, "rev-parse", "HEAD"); at != msg.Wt.ForkPoint {
		t.Errorf("at %s, the snapshot is %s", at, msg.Wt.ForkPoint)
	}
	said := filepath.Join(want, "said.txt")
	if _, err := os.Stat(said); err == nil {
		t.Fatal("the message was typed before the record")
	}
	cmd, _ := g.s.Update(msg)
	kids := g.h.tree.Children(g.parent.ID)
	if len(kids) != 1 {
		t.Fatalf("children = %d", len(kids))
	}
	k := kids[0]
	if k.AgentRuntime != "grok" || k.WorktreePath != want || k.WorktreeBranch != msg.Wt.Branch || k.ResumeID == "" || k.ResumeID == gkNamed || k.ResumeID != msg.Conv || k.Process.TmuxPID != msg.Wt.PID {
		t.Errorf("child %+v", k)
	}
	if st := g.s.agents.Started[msg.Name]; st.Conv != msg.Conv || st.Role != "Gx" || st.Effort != "high" || st.Model != "grok-4.7" {
		t.Errorf("started %+v", st)
	}
	listed := false
	for _, o := range g.open(t) {
		listed = listed || o.Session == k.ResumeID && o.PID == k.Process.TmuxPID && o.Cwd == want
	}
	if !listed {
		t.Errorf("Grok's list %+v has no row of the record", g.open(t))
	}
	if cmd == nil {
		t.Fatal("nothing types the first message")
	}
	runAll(g.s, cmd)
	if g.h.notice != "Sent "+msg.Name+" its first message" {
		t.Errorf("notice %q\n%s", g.h.notice, g.run("capture-pane", "-p", "-t", msg.Wt.Pane))
	}
	g.waitFor(t, "the first message", func() bool { raw, _ := os.ReadFile(said); return string(raw) == "try the other way\n" })
	g.parentUntouched(t)
	if p, ok, err := madeProject(g.h.ws, want); err != nil || !ok || p.ID != g.alpha.ID {
		t.Errorf("the folder belongs to %+v %v %v", p, ok, err)
	}
}

func TestTheCopyStartsFromTheUnsavedWorkOfTheParent(t *testing.T) {
	g := newGKLive(t, "")
	if err := os.WriteFile(filepath.Join(g.alpha.Path, "new.txt"), []byte("unsaved"), 0o600); err != nil {
		t.Fatal(err)
	}
	msg := g.start(t, "carry it on")
	if msg.Err != nil {
		t.Fatal(msg.Err)
	}
	if raw, err := os.ReadFile(filepath.Join(msg.Wt.Path, "new.txt")); err != nil || string(raw) != "unsaved" {
		t.Errorf("%q %v", raw, err)
	}
}

func TestACopyThatCannotBeProvenIsStoppedAndNothingIsTyped(t *testing.T) {
	for mode, want := range map[string]struct {
		why   string
		short string
		left  bool
	}{
		"never-listed":   {"made no copy Arbor can use in 3s: its list of open sessions named no copy", "Grok Build named no copy in 3s", true},
		"parents-folder": {"which Arbor does not accept", "its folder was refused: it is ", true},
		"wrong-commit":   {"not at the snapshot's commit", "its folder was refused: it is not at the snapshot's commit", true},
		"too-old":        {"", "Grok Build ended before it named a copy (is it too old?)", false},
	} {
		t.Run(mode, func(t *testing.T) {
			g := newGKLive(t, mode)
			msg := g.start(t, "try it")
			if msg.Err == nil || !tmuxdesk.StartedNothing(msg.Err) || !strings.Contains(msg.Err.Error(), want.why) || msg.Wt != nil || msg.FirstMessage != "" {
				t.Fatalf("%v, worktree %+v, message %q", msg.Err, msg.Wt, msg.FirstMessage)
			}
			path := filepath.Join(g.home, "worktrees", "of-"+filepath.Base(g.alpha.Path), "try-it")
			_, err := os.Stat(path)
			if (err == nil) != want.left || want.left && !strings.Contains(msg.Err.Error(), "is left at "+path+"; grok worktree rm try-it takes it away") {
				t.Errorf("the worktree: %v; told %q", err, msg.Err)
			}
			g.h.logs = nil
			g.s.Update(msg)
			if !strings.HasPrefix(g.h.notice, "Not branched: "+want.short) || len([]rune(g.h.notice)) > 160 || strings.Contains(g.h.notice, "grok worktree rm try-it takes it away") != want.left {
				t.Errorf("notice of %d: %q", len([]rune(g.h.notice)), g.h.notice)
			}
			log := strings.Join(g.h.logs, "\n")
			if want.left && !strings.Contains(log, "is left at "+path+"; grok worktree rm try-it takes it away") || !strings.Contains(log, "the message it did not get: try it") {
				t.Errorf("log:\n%s", log)
			}
			for _, l := range g.h.logs {
				if len([]rune(l)) > 300 {
					t.Errorf("a log line of %d is cut: %s", len([]rune(l)), l)
				}
			}
			if notes, err := g.h.ws.StartNotes(); err != nil || len(notes) != 0 {
				t.Errorf("%d notes left, %v", len(notes), err)
			}
			if kids := g.h.tree.Children(g.parent.ID); len(kids) != 0 {
				t.Errorf("recorded %+v", kids[0])
			}
			if got := g.sessions(); got != "gk1 keeper" {
				t.Errorf("tmux still has %q", got)
			}
			if got := gkGit(t, g.alpha.Path, "branch", "--list", "arbor/*"); got != "" {
				t.Errorf("branches %q", got)
			}
			for _, dir := range []string{path, g.alpha.Path} {
				if _, err := os.Stat(filepath.Join(dir, "said.txt")); err == nil {
					t.Errorf("something was typed in %s", dir)
				}
			}
			g.parentUntouched(t)
		})
	}
}

func TestTwoCopiesOfOneAgentGetTheirOwnFoldersAndSessions(t *testing.T) {
	g := newGKLive(t, "")
	x := g.start(t, "same words")
	if x.Err != nil {
		t.Fatal(x.Err)
	}
	g.s.Update(x)
	y := g.start(t, "same words")
	if y.Err != nil {
		t.Fatal(y.Err)
	}
	if filepath.Base(y.Wt.Path) != "same-words-2" || y.Wt.Branch != "arbor/same-words-2" || x.Wt.Path == y.Wt.Path || x.Conv == y.Conv || x.Conv == "" || y.Conv == "" || x.Name == y.Name {
		t.Errorf("%+v %q %q and %+v %q %q", x.Wt, x.Conv, x.Name, y.Wt, y.Conv, y.Name)
	}
	g.parentUntouched(t)
}

func TestACopysProcessDoesNotHoldTheParentsSession(t *testing.T) {
	k := programs.ByID(programs.IDGrok)
	line := func(words ...string) []string { return append([]string{"/opt/bin/grok"}, words...) }
	if holdsConversation(k, line(k.CopyWords("try-it", "abc", gkNamed)...), gkNamed, false) {
		t.Error("the copy holds it")
	}
	if !holdsConversation(k, line("--resume", gkNamed), gkNamed, false) {
		t.Error("the parent does not hold it")
	}
}

func TestABusyGrokBuildAgentIsNotBranched(t *testing.T) {
	for why, want := range map[string]string{
		tmuxdesk.GrokWorkingWhy: "Grok Build is working right now, so the agent is not branched; branch it once it is idle",
		tmuxdesk.GrokAsksWhy:    "The agent is not branched while it is not idle at its box (" + tmuxdesk.GrokAsksWhy + "); branch it once it is idle",
	} {
		r := gkBranchRig(t)
		r.s.agents.BasicPanes[0].NotIdle = why
		if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil || r.h.notice != want || len(r.opts) != 0 {
			t.Errorf("%s: notice %q starts %d", why, r.h.notice, len(r.opts))
		}
	}
}

func TestAGrokBuildAgentWithoutASessionOfArborsIsNotBranched(t *testing.T) {
	r := gkBranchRig(t)
	r.parent.ResumeID = ""
	if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil || !strings.Contains(r.h.notice, "an older Arbor started it") {
		t.Errorf("notice %q", r.h.notice)
	}
}

func (g *gkLive) nextArbor(t *testing.T) {
	t.Helper()
	notes, err := g.h.ws.StartNotes()
	if err != nil || len(notes) != 1 {
		t.Fatalf("%d notes, %v", len(notes), err)
	}
	for _, n := range notes {
		n.Writer = goneProcess(t)
		if err := g.h.ws.PutStartNote(n); err != nil {
			t.Fatal(err)
		}
	}
	desk := tmuxdesk.New()
	desk.Socket = g.socket
	g.s = &State{}
	g.s.Start(g.h)
	g.s.EnableDesk(desk)
	g.s.agents.Ctx = context.Background()
	g.s.agents.Started = map[string]StartedAgent{}
	g.h.notice = ""
	look := lookAtStarts(context.Background(), desk, g.h.ws, claudecode.PSStart)
	if !look.read {
		t.Fatal(look.why)
	}
	g.s.takeCutStarts(look)
}

func (g *gkLive) cutOff(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	g.s.agents.Ctx = ctx
	g.ask(t)
	cmd := g.s.AcceptBranchInstruction("try it")
	for step := 0; cmd != nil && step < 2; step++ {
		cmd, _ = g.s.Update(cmd())
	}
	if cmd == nil {
		t.Fatalf("no start: %q", g.h.notice)
	}
	g.s.desk.ReadProcessTable = func(context.Context) (map[int]int, error) { return nil, errors.New("not now") }
	done := make(chan struct{})
	go func() { defer close(done); cmd() }()
	t.Cleanup(func() { cancel(); <-done })
	g.waitFor(t, "the copy", func() bool { return len(g.open(t)) == 2 })
}

func TestACopyArborNeverCheckedIsToldAndGetsNoMessage(t *testing.T) {
	g := newGKLive(t, "")
	g.cutOff(t)
	g.nextArbor(t)
	for _, want := range []string{"had not checked and recorded the folder of this copy", "did not get its message", "is named try-it, in " + filepath.Join(g.home, "worktrees") + "; grok worktree rm try-it takes it away"} {
		if !strings.Contains(g.h.notice, want) {
			t.Errorf("notice %q lacks %q", g.h.notice, want)
		}
	}
	notes, err := g.h.ws.StartNotes()
	if err != nil || len(notes) != 0 || len(g.s.starts.owed) != 0 {
		t.Errorf("still offered: %+v %+v %v", notes, g.s.starts.owed, err)
	}
	for _, o := range g.open(t) {
		if _, err := os.Stat(filepath.Join(o.Cwd, "said.txt")); err == nil {
			t.Errorf("something was typed in %s", o.Cwd)
		}
	}
}

func TestARecordedCopyIsStillOfferedItsMessage(t *testing.T) {
	g := newGKLive(t, "")
	msg := g.start(t, "try it")
	if msg.Err != nil {
		t.Fatal(msg.Err)
	}
	g.s.recordWorktreeStart(msg)
	g.nextArbor(t)
	if !strings.Contains(g.h.notice, "it started without its first message") || len(g.s.starts.owed) != 1 || g.s.starts.owed[0].First.Text != "try it" {
		t.Errorf("notice %q, owed %+v", g.h.notice, g.s.starts.owed)
	}
}

func TestAStartCutOffThatRunsNoMoreNamesTheWorktreeItMayHaveLeft(t *testing.T) {
	g := newGKLive(t, "")
	msg := g.start(t, "try it")
	if msg.Err != nil {
		t.Fatal(msg.Err)
	}
	g.run("kill-session", "-t", "="+msg.Name)
	g.nextArbor(t)
	if !strings.Contains(g.h.notice, "may have left a worktree named try-it in "+filepath.Join(g.home, "worktrees")+"; grok worktree rm try-it takes it away") {
		t.Errorf("notice %q", g.h.notice)
	}
}

func TestWaitingForACopyEndsWithTheProcessAndPassesAnOldEntryBy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GROK_HOME", home)
	m, _, _, _ := newState(t)
	m.EnableDesk(tmuxdesk.New())
	k, procs := programs.ByID(programs.IDGrok), map[int]int{}
	m.desk.ReadProcessTable = func(context.Context) (map[int]int, error) { return procs, nil }
	began := time.Now()
	if _, err := m.waitForCopy(context.Background(), k, gkNamed, "try-it", 4242); err == nil || !strings.Contains(err.Error(), "ended before it named a copy") || time.Since(began) > 10*time.Second {
		t.Errorf("%v after %s", err, time.Since(began))
	}
	list := func(cwd string) {
		row := `[{"session_id":"019b1a2c-0000-7000-8000-00000000000a","pid":4242,"cwd":"` + cwd + `"}]`
		if err := os.WriteFile(filepath.Join(home, "active_sessions.json"), []byte(row), 0o600); err != nil {
			t.Error(err)
		}
	}
	procs = map[int]int{4242: 1}
	list("/work/older")
	time.AfterFunc(time.Second, func() { list("/made/try-it") })
	if o, err := m.waitForCopy(context.Background(), k, gkNamed, "try-it", 4242); err != nil || o.Cwd != "/made/try-it" {
		t.Errorf("%+v %v", o, err)
	}
}
