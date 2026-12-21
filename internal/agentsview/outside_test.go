package agentsview

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests are about the Claude sessions Arbor did not start: reading
// the cards, telling a live process from a stale card, finding the pane,
// filing the session under its project, and the keys that act on it. Nothing
// here touches the real ~/.claude or the real tmux.

const (
	procA = "Fri Nov 13 04:21:51 2026"
	procB = "Fri Nov 13 05:00:00 2026"
)

// fakeProcs is the process table the checks ask: pid -> start time.
type fakeProcs struct {
	mu     sync.Mutex
	starts map[int]string
}

func (p *fakeProcs) ps(pid int) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.starts[pid]; ok {
		return s, nil
	}
	return "", errors.New("gone")
}

func (p *fakeProcs) kill(pid int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.starts, pid)
}

// writeCard writes ~/.claude/sessions/<pid>.json in dir.
func writeCard(t *testing.T, dir string, pid int, sid, cwd, start, status string) {
	t.Helper()
	text := `{"pid":` + strconv.Itoa(pid) + `,"sessionId":"` + sid + `","cwd":"` + cwd + `","procStart":"` + start +
		`","kind":"interactive","tmux":"proj:@1.%35","status":"` + status + `"}`
	if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(pid)+".json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// ---- reading the machine ----

func TestOnlyACardWhoseProcessIsAliveAndStartedWhenItSaysIsLive(t *testing.T) {
	dir := t.TempDir()
	procs := &fakeProcs{starts: map[int]string{100: procA, 200: procB}}
	writeCard(t, dir, 100, "s-live", "/w", procA, "idle")
	writeCard(t, dir, 200, "s-reused-pid", "/w", procA, "idle") // pid 200 now belongs to a newer process
	writeCard(t, dir, 300, "s-kill9", "/w", procA, "idle")      // the process is gone, the card stayed
	live := interactiveCards(liveCardsAll(dir, procs.ps))
	if len(live) != 1 || live[100].SessionID != "s-live" {
		t.Fatalf("live cards = %+v, want only pid 100", live)
	}
	if got := interactiveCards(liveCardsAll("", procs.ps)); got != nil {
		t.Errorf("no folder, no cards: %+v", got)
	}
}

func TestACardMakesTheListedSessionSayWhatItsConversationAndFolderAreNow(t *testing.T) {
	cards := map[int]claudecode.Card{100: {PID: 100, SessionID: "after-clear", Cwd: "/w/sub"}}
	list := []claudecode.Session{
		{PID: 100, SessionID: "before-clear", Cwd: "/w", Kind: claudecode.KindInteractive},
		{PID: 101, SessionID: "other", Cwd: "/x", Kind: claudecode.KindInteractive},
	}
	applyCards(list, cards)
	if list[0].SessionID != "after-clear" || list[0].Cwd != "/w/sub" {
		t.Errorf("the card must win over the list: %+v", list[0])
	}
	if list[1].SessionID != "other" {
		t.Errorf("a session with no card is left as listed: %+v", list[1])
	}
	GiveIDs(list, nil)
	if list[0].ID != "term-after-clear" {
		t.Errorf("id = %q", list[0].ID)
	}
}

func TestOutsideSessionsAreTheOnesWithALiveCardAndAPaneOnArborsServer(t *testing.T) {
	list := []claudecode.Session{
		{ID: "term-a", PID: 100, Kind: claudecode.KindInteractive},
		{ID: "term-nopane", PID: 101, Kind: claudecode.KindInteractive}, // a plain terminal, or another tmux server
		{ID: "term-ours", PID: 102, Kind: claudecode.KindInteractive},   // Arbor started it this run: the origin table says so (origin.go), not this
		{ID: "term-wrongpane", PID: 103, Kind: claudecode.KindInteractive},
		{ID: "term-nocard", PID: 104, Kind: claudecode.KindInteractive}, // no live card: stale or unknown
	}
	cards := map[int]claudecode.Card{
		100: {PID: 100, SessionID: "a", Cwd: "/w", ProcStart: procA, Status: "idle", Tmux: "proj:@1.%35"},
		101: {PID: 101, SessionID: "b", Cwd: "/w", ProcStart: procA, Tmux: "x:@1.%1"},
		102: {PID: 102, SessionID: "c", Cwd: "/w", ProcStart: procA, Tmux: "ours:@1.%7"},
		103: {PID: 103, SessionID: "d", Cwd: "/w", ProcStart: procA, Tmux: "other:@3.%99"}, // the card names a pane the walk did not reach
	}
	tm := tmuxResult{
		Names:    map[string]string{"term-a": "proj", "term-ours": "ours", "term-wrongpane": "w"},
		Panes:    map[string]string{"term-a": "%35", "term-ours": "%7", "term-wrongpane": "%4"},
		PanePIDs: map[string]int{"term-a": 900, "term-ours": 901, "term-wrongpane": 902},
	}
	got := outsideSessions(list, cards, tm)
	if _, ours := got["term-ours"]; len(got) != 2 || !ours {
		t.Fatalf("outside = %+v, want term-a and term-ours", got)
	}
	o := got["term-a"]
	if o.PID != 100 || o.ProcStart != procA || o.SessionID != "a" || o.Pane != "%35" || o.PanePID != 900 || o.TmuxSession != "proj" || o.Status != "idle" {
		t.Errorf("outside = %+v", o)
	}
}

// ---- which project a session is filed under ----

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// repoWithWorktrees makes a project repo with a Claude-style worktree inside it
// and a linked worktree next to it, on their own branches.
func repoWithWorktrees(t *testing.T, repo string) (inside, beside string) {
	t.Helper()
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "init")
	inside = filepath.Join(repo, ".claude", "worktrees", "wt-in")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/inside", inside)
	beside = filepath.Join(t.TempDir(), "repo-beside")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/beside", beside)
	beside, _ = filepath.EvalSymlinks(beside)
	return inside, beside
}

func TestASessionIsFiledUnderTheProjectOfItsRepoWhereverItsWorktreeIs(t *testing.T) {
	s, _, alpha, _ := newState(t)
	inside, beside := repoWithWorktrees(t, alpha.Path)
	other := t.TempDir()
	if err := os.MkdirAll(filepath.Join(alpha.Path, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	list := []claudecode.Session{
		{ID: "main", Cwd: alpha.Path}, {ID: "sub", Cwd: filepath.Join(alpha.Path, "sub")},
		{ID: "in", Cwd: inside}, {ID: "beside", Cwd: beside}, {ID: "nowhere", Cwd: other},
	}
	groups := groupSessions(s.host.Workspace(), list)
	for _, id := range []string{"main", "sub", "in", "beside"} {
		if g := groups[id]; !g.Found || g.ProjectID != alpha.ID {
			t.Errorf("%s: group %+v, want project %s", id, g, alpha.ID)
		}
	}
	if g := groups["nowhere"]; g.Found {
		t.Errorf("a folder that is no project's goes under Other, got %+v", g)
	}
	// a session in a linked worktree is marked with that worktree's branch; the project's own folder is not
	if got := linkedWorktreeBranch(beside); got != "feat/beside" {
		t.Errorf("branch of the worktree beside = %q", got)
	}
	if got := linkedWorktreeBranch(filepath.Join(inside, "x")); got != "feat/inside" {
		t.Errorf("branch of a subfolder of the worktree inside = %q", got)
	}
	if got := linkedWorktreeBranch(alpha.Path); got != "" {
		t.Errorf("the project's own folder has no worktree branch, got %q", got)
	}
	if got := linkedWorktreeRepo(beside); got != alpha.Path {
		t.Errorf("repo of the worktree beside = %q, want %q", got, alpha.Path)
	}
}

func TestOutsideRowsAreMarkedAndStayUnderOtherWhenNoProjectOwnsThem(t *testing.T) {
	s, _, alpha, _ := newState(t)
	_, beside := repoWithWorktrees(t, alpha.Path)
	in := claudecode.Session{ID: "term-a", SessionID: "a", Cwd: alpha.Path, Kind: claudecode.KindInteractive, PID: 100, State: claudecode.StateIdle}
	wt := claudecode.Session{ID: "term-b", SessionID: "b", Cwd: beside, Kind: claudecode.KindInteractive, PID: 101, State: claudecode.StateIdle}
	out := claudecode.Session{ID: "term-c", SessionID: "c", Cwd: t.TempDir(), Kind: claudecode.KindInteractive, PID: 102, State: claudecode.StateIdle}
	list := []claudecode.Session{in, wt, out}
	place(s, nil, list...)
	s.agents.Groups = groupSessions(s.host.Workspace(), list)
	a := &s.agents
	a.TmuxNames = map[string]string{"term-a": "a", "term-b": "b", "term-c": "c"}
	a.TmuxPanes = map[string]string{"term-a": "%1", "term-b": "%2", "term-c": "%3"}
	a.Outside = map[string]OutsideSession{}
	for _, sess := range list {
		a.Outside[sess.ID] = OutsideSession{PID: sess.PID, ProcStart: procA, SessionID: sess.SessionID, Cwd: sess.Cwd, Branch: linkedWorktreeBranch(sess.Cwd)}
	}
	s.host.(*fakeHost).view = 0 // the open project is alpha
	marks := map[string]string{}
	project := map[string]string{}
	for _, r := range s.treeRows() {
		if r.Outside != nil {
			marks[r.Session.ID], project[r.Session.ID] = r.Mark, r.ProjectID
		}
	}
	if marks["term-a"] != "outside" || marks["term-b"] != "outside · feat/beside" || marks["term-c"] != "outside" {
		t.Errorf("marks = %v", marks)
	}
	if project["term-a"] != alpha.ID || project["term-b"] != alpha.ID || project["term-c"] != "" {
		t.Errorf("projects = %v (the folder of no project stays under Other)", project)
	}
	// only the project's agents become tree entries: Other's does not
	var ids []string
	for _, e := range s.TreeEntries() {
		if e.Outside {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) != 2 {
		t.Errorf("tree entries = %v, want the two in the project", ids)
	}
	for _, e := range s.TreeEntries() {
		if e.ID == "term-b" && (e.PID != 101 || e.ProcStart != procA || e.SessionID != "b" || e.Branch != "feat/beside") {
			t.Errorf("entry = %+v", e)
		}
	}
}

// ---- the letter ----

func TestAnAdoptedAgentKeepsItsLetterThroughClear(t *testing.T) {
	r, _ := labelRig(t)
	a := &r.s.agents
	a.Outside = map[string]OutsideSession{"s1": {PID: 4242, ProcStart: procA, SessionID: "s1"}}
	r.s.syncLabels()
	before := r.s.LabelOf("claude:s1")
	if before == "" {
		t.Fatal("the adopted agent has no letter")
	}
	// /clear: the session id, and so the row key, changes; the process does not
	a.Sessions[0].ID = "term-new"
	a.Groups["term-new"] = a.Groups["s1"]
	a.TmuxNames["term-new"], a.TmuxPanes["term-new"] = a.TmuxNames["s1"], a.TmuxPanes["s1"]
	delete(a.Groups, "s1")
	a.Outside = map[string]OutsideSession{"term-new": {PID: 4242, ProcStart: procA, SessionID: "new"}}
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:term-new"); got != before {
		t.Fatalf("the letter changed through /clear: %q -> %q", before, got)
	}
	if key := r.s.keyOfLabel(before); key != "claude:term-new" {
		t.Errorf("the letter now shows %q", key)
	}
	// another process in the same pane is another agent, but a restart: the one
	// new identity in that tmux session takes over the missing one's label
	// (agents_labels.go, rule "a restarted agent keeps its label")
	a.Outside = map[string]OutsideSession{"term-new": {PID: 5000, ProcStart: procB, SessionID: "new"}}
	r.s.syncLabels()
	if got := r.s.LabelOf("claude:term-new"); got != before {
		t.Errorf("a restart in the same tmux session got %q, want the old letter %q", got, before)
	}
}

// ---- b: forking an adopted agent ----

// outsideRig is a branch rig whose parent is an adopted agent: a card in a
// temporary sessions folder, a fake process table, and a linked worktree of a
// real throwaway repo as the folder it works in.
type outsideRig struct {
	*branchRig
	cards string
	procs *fakeProcs
	wt    string // the folder the adopted session works in (a linked worktree)
}

func newOutsideRig(t *testing.T) *outsideRig {
	t.Helper()
	r := &outsideRig{branchRig: newBranchRig(t, tree.RuntimeClaude)}
	_, r.wt = repoWithWorktrees(t, r.alpha.Path)
	r.cards = t.TempDir()
	r.procs = &fakeProcs{starts: map[int]string{4343: procA}}
	r.s.SetOutsideOps(r.cards, r.procs.ps, func(int, syscall.Signal) error { return nil })
	writeCard(t, r.cards, 4343, "sess-card", r.wt, procA, "idle")
	r.parent.Outside, r.parent.Process.ClaudePID, r.parent.Process.ClaudeStart, r.parent.ClaudeCwd = true, 4343, procA, r.wt
	r.g.root = r.wt
	return r
}

func TestAnIdleLiveAdoptedAgentIsForkedFromItsCardsConversationAndItsWorktreeRoot(t *testing.T) {
	r := newOutsideRig(t)
	r.branch(t, "try it differently")
	if got := strings.Join(r.g.calls, ","); got != "root:"+r.wt+",snapshot,slug,worktree:snap123,start,started" {
		t.Fatalf("order = %q (the snapshot must be of the worktree's root, before anything is made)", got)
	}
	o := r.opts[0]
	if o.Fork == nil || o.Fork.From != "sess-card" || o.Fork.Instruction != "try it differently" {
		t.Fatalf("fork = %+v: must fork the conversation the card names", o.Fork)
	}
	kids := r.h.tree.Children(r.parent.ID)
	if len(kids) != 1 {
		t.Fatalf("children = %d", len(kids))
	}
	info, ok := kids[0].BranchInfo()
	if !ok || info.Base != "feat/beside" || info.Parent != r.parent.ID || !strings.HasPrefix(info.Branch, "arbor/") || info.Outside {
		t.Errorf("child = %+v: it starts from the worktree's own branch and has an arbor/ branch", info)
	}
	if r.parent.Paused || !r.parent.Outside || r.parent.Process.ClaudePID != 4343 {
		t.Errorf("the adopted parent was touched: %+v", r.parent)
	}
}

func TestAnAdoptedAgentIsNotForkedUnlessLiveAndIdle(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*outsideRig)
		want   string
	}{
		{"busy", func(r *outsideRig) { writeCard(t, r.cards, 4343, "sess-card", r.wt, procA, "busy") }, "busy"},
		{"process is gone", func(r *outsideRig) { r.procs.kill(4343) }, "ended or been replaced"},
		{"pid reused", func(r *outsideRig) { r.procs.starts[4343] = procB }, "ended or been replaced"},
		{"the node recorded another process", func(r *outsideRig) { r.parent.Process.ClaudeStart = procB }, "ended or been replaced"},
		{"no card", func(r *outsideRig) { _ = os.Remove(filepath.Join(r.cards, "4343.json")) }, "can't read that session's card"},
		{"two cards one conversation", func(r *outsideRig) {
			r.procs.starts[4444] = procB
			writeCard(t, r.cards, 4444, "sess-card", r.wt, procB, "idle")
		}, "Two running sessions"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newOutsideRig(t)
			c.mutate(r)
			if cmd := r.s.BeginAgentBranch(r.s.host.Project(), r.parent); cmd != nil {
				t.Fatal("a refused branch returns no command")
			}
			if r.s.agents.Prompt.branch != nil || !strings.Contains(r.h.notice, c.want) {
				t.Errorf("question open %v, notice %q, want one containing %q", r.s.agents.Prompt.branch != nil, r.h.notice, c.want)
			}
			if len(r.g.calls) != 0 || len(r.opts) != 0 {
				t.Errorf("a refused branch must do nothing: %v", r.g.calls)
			}
		})
	}
}

func TestTheCheckIsMadeAgainWhenEnterIsPressed(t *testing.T) {
	r := newOutsideRig(t)
	r.ask(t) // idle at b
	writeCard(t, r.cards, 4343, "sess-card", r.wt, procA, "busy")
	r.enter(t, "go")
	if len(r.g.calls) != 0 || len(r.opts) != 0 {
		t.Fatalf("it went busy while the question was open, so nothing may start: %v", r.g.calls)
	}
	if !strings.Contains(r.h.notice, "busy") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestTheConversationToForkIsTheOneTheCardNamesAtEnter(t *testing.T) {
	r := newOutsideRig(t)
	r.ask(t)
	writeCard(t, r.cards, 4343, "sess-after-clear", r.wt, procA, "idle") // /clear while the question was open
	r.enter(t, "go")
	if len(r.opts) != 1 || r.opts[0].Fork.From != "sess-after-clear" {
		t.Fatalf("opts = %+v", r.opts)
	}
}

func TestAnAgentArborStartedIsForkedAsBeforeAndNeverChecked(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude) // no card, no outside marks
	r.branch(t, "go")
	if len(r.opts) != 1 || r.opts[0].Fork.From != "sess-long" {
		t.Fatalf("opts = %+v", r.opts)
	}
	if why := r.s.OutsideForkRefusal(r.parent); why != "" {
		t.Errorf("refusal for an Arbor agent: %q", why)
	}
}

// ---- w: the stop ----

func TestStoppingAnAdoptedAgentIsSIGTERMToItsPidAfterTheStartTimeCheck(t *testing.T) {
	s, _, _, _ := newState(t)
	dir := t.TempDir()
	procs := &fakeProcs{starts: map[int]string{4343: procA}}
	var signalled []int
	var sigs []syscall.Signal
	s.SetOutsideOps(dir, procs.ps, func(pid int, sig syscall.Signal) error {
		signalled, sigs = append(signalled, pid), append(sigs, sig)
		procs.kill(pid) // Claude Code exits on SIGTERM
		return nil
	})
	s.agents.outside.wait = time.Second
	writeCard(t, dir, 4343, "s", "/w", procA, "idle")
	if err := s.OutsideStop(context.Background(), 4343, procA); err != nil {
		t.Fatal(err)
	}
	if len(signalled) != 1 || signalled[0] != 4343 || sigs[0] != syscall.SIGTERM {
		t.Fatalf("signals = %v %v, want a single SIGTERM to 4343", signalled, sigs)
	}
}

func TestAStopIsRefusedWhenThePidIsNotTheRecordedProcessOrHasNoCard(t *testing.T) {
	for name, setup := range map[string]func(dir string, p *fakeProcs){
		"the pid was reused":  func(dir string, p *fakeProcs) { p.starts[4343] = procB },
		"the process is gone": func(dir string, p *fakeProcs) { p.kill(4343) },
		"no card names it":    func(dir string, p *fakeProcs) { _ = os.Remove(filepath.Join(dir, "4343.json")) },
		"the card is another process's": func(dir string, p *fakeProcs) {
			writeCard(t, dir, 4343, "s", "/w", procB, "idle")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _, _ := newState(t)
			dir := t.TempDir()
			procs := &fakeProcs{starts: map[int]string{4343: procA}}
			signalled := 0
			s.SetOutsideOps(dir, procs.ps, func(int, syscall.Signal) error { signalled++; return nil })
			writeCard(t, dir, 4343, "s", "/w", procA, "idle")
			setup(dir, procs)
			if err := s.OutsideStop(context.Background(), 4343, procA); err == nil {
				t.Fatal("want a refusal")
			}
			if signalled != 0 {
				t.Fatal("a refused stop must not signal anything")
			}
		})
	}
}

func TestAStopThatDoesNotEndTheProcessIsNotReportedAsStopped(t *testing.T) {
	s, _, _, _ := newState(t)
	dir := t.TempDir()
	procs := &fakeProcs{starts: map[int]string{4343: procA}}
	s.SetOutsideOps(dir, procs.ps, func(int, syscall.Signal) error { return nil }) // it ignores SIGTERM
	s.agents.outside.wait = 250 * time.Millisecond
	writeCard(t, dir, 4343, "s", "/w", procA, "idle")
	if err := s.OutsideStop(context.Background(), 4343, procA); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Fatalf("err = %v", err)
	}
}

// ---- D ----

func TestDOnAnAdoptedAgentDiffsItsFolderAgainstHEAD(t *testing.T) {
	r := newDiffRig(t, false)
	r.node.Outside, r.node.Process.ClaudePID, r.node.Process.ClaudeStart, r.node.ClaudeCwd = true, 4343, procA, "/work/repo/sub"
	r.d(t)
	if got := strings.Join(r.g.calls, "|"); got != "statrepo /work/repo/sub|diffrepo /work/repo/sub" {
		t.Fatalf("D asked git for %q, want the folder against HEAD and nothing with a worktree, fork point or base", got)
	}
	pane, ok := r.s.diffPane(80, 20)
	if !ok || !strings.Contains(pane, "against HEAD of its folder") || !strings.Contains(pane, "b.go") || !strings.Contains(pane, "+against HEAD of /work/repo/sub") {
		t.Fatalf("pane (%v):\n%s", ok, pane)
	}
	r.g.calls = nil
	r.d(t)
	r.d(t) // D again puts it away
	if _, ok := r.s.diffPane(80, 20); ok || len(r.g.calls) != 0 {
		t.Errorf("second D: pane on %v, git calls %v", ok, r.g.calls)
	}
}

func TestDOnAnAdoptedAgentWithNoKnownFolderSaysSo(t *testing.T) {
	r := newDiffRig(t, false)
	r.node.Outside, r.node.Process.ClaudePID, r.node.Process.ClaudeStart = true, 4343, procA
	r.d(t)
	if len(r.g.calls) != 0 || !strings.Contains(r.h.notice, "doesn't know which folder") {
		t.Errorf("calls %v notice %q", r.g.calls, r.h.notice)
	}
}

// ---- W ----

func TestWJumpsToAnAdoptedAgentThatNeedsYou(t *testing.T) {
	s, _, alpha, _ := newState(t)
	sess := claudecode.Session{ID: "term-a", SessionID: "a", Cwd: alpha.Path, Kind: claudecode.KindInteractive, PID: 100, State: claudecode.StateNeedsYou, Reason: "waiting for your permission"}
	place(s, map[string]workspace.Project{"term-a": alpha}, sess)
	a := &s.agents
	a.TmuxNames, a.TmuxPanes = map[string]string{"term-a": "proj"}, map[string]string{"term-a": "%1"}
	a.Outside = map[string]OutsideSession{"term-a": {PID: 100, ProcStart: procA, SessionID: "a", Cwd: alpha.Path}}
	rows := s.nextUpRows()
	if len(rows) != 1 || rows[0].Outside == nil || rows[0].Key != "claude:term-a" {
		t.Fatalf("next-up rows = %+v", rows)
	}
}

// a keypress helper the Agents view tests share
var _ = tea.KeyMsg{}
