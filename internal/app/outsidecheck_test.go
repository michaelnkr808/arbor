package app

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/inboxview"
	"github.com/michaelnkr808/arbor/internal/outsidecheck"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Codex as the outside check, wired in the shell (outsidecheck.go): the
// autopilot's review of its pull requests, and the daily
// read of a lead's decisions log with its inbox flag. Every Codex, Claude, gh
// and git here is a stand-in.

// noCodex is the Codex every test sees unless it installs its own: none.
type noCodex struct{}

func (noCodex) Available() bool { return false }
func (noCodex) Limits(context.Context) (codexcli.Limits, error) {
	return codexcli.Limits{}, codexcli.ErrNotInstalled
}
func (noCodex) Exec(context.Context, codexcli.ExecOptions) (codexcli.Result, error) {
	return codexcli.Result{}, codexcli.ErrNotInstalled
}

// stubCodex is a Codex that answers with a canned text and counts its turns.
type stubCodex struct {
	mu     sync.Mutex
	answer string
	execs  []codexcli.ExecOptions
	limits codexcli.Limits
}

func (*stubCodex) Available() bool                                   { return true }
func (s *stubCodex) Limits(context.Context) (codexcli.Limits, error) { return s.limits, nil }
func (s *stubCodex) Exec(_ context.Context, o codexcli.ExecOptions) (codexcli.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execs = append(s.execs, o)
	return codexcli.Result{Text: s.answer}, nil
}
func (s *stubCodex) turns() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.execs) }

// useCodex installs a Codex for this test.
func useCodex(t *testing.T, c outsidecheck.Codex) {
	t.Helper()
	old := outsideCodexClient
	outsideCodexClient = func() outsidecheck.Codex { return c }
	t.Cleanup(func() { outsideCodexClient = old })
}

// reviewLog records what the stand-in reviews did.
type reviewLog struct {
	mu    sync.Mutex
	ran   []string // roles, in order
	posts []string // "header|number"
	dirs  []string
}

func (l *reviewLog) snapshot() (ran, posts []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.ran...), append([]string(nil), l.posts...)
}

// standIns replaces the programs the outside check's env runs: reviews, gh
// and git. prs is what gh pr list prints; trees what git worktree list prints.
func standIns(m *Model, prs, trees string, claude bool) (*outsidecheck.Env, *reviewLog) {
	env := m.outsideEnv()
	log := &reviewLog{}
	env.ClaudeRole = func() (workspace.Role, bool) {
		return workspace.Role{Name: "Reviewer", Backend: workspace.BackendClaudeCode}, claude
	}
	env.Once = func(_ context.Context, _ review.Target, role workspace.Role) (string, error) {
		log.mu.Lock()
		defer log.mu.Unlock()
		log.ran = append(log.ran, role.Name)
		return "findings of " + role.Name, nil
	}
	env.Post = func(_ context.Context, dir string, number int, body string) error {
		log.mu.Lock()
		defer log.mu.Unlock()
		log.posts = append(log.posts, strings.SplitN(body, "\n", 2)[0]+"|"+strconv.Itoa(number))
		log.dirs = append(log.dirs, dir)
		return nil
	}
	env.Marked = func(context.Context, string, int, string) (bool, error) { return false, nil }
	env.FindPR = func(ctx context.Context, dir string) (int, string, string, error) {
		head, _ := review.Head(ctx, dir) // the pull request holds what is checked out
		return 7, "o/r", head, nil
	}
	env.GH = func(context.Context, string, ...string) ([]byte, error) { return []byte(prs), nil }
	env.Git = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "status" {
			return nil, nil // clean
		}
		return []byte(trees), nil
	}
	env.Resolve = func(_ context.Context, dir string) (review.Target, error) {
		return review.Target{Dir: dir, Branch: filepath.Base(dir), Base: "origin/main"}, nil
	}
	return env, log
}

func TestAutopilotPullRequestGetsOneReviewPerHeadAndNotOthers(t *testing.T) {
	l := newLeadEnv(t)
	m := l.m
	m.keys.settings.CodexAutoReviewOff = false
	useCodex(t, &stubCodex{})
	started := time.Date(2026, 11, 26, 18, 0, 0, 0, time.UTC)
	prs := `[{"number":7,"headRefName":"feat","headRefOid":"aaa","url":"https://github.com/o/r/pull/7","createdAt":"2026-11-26T20:00:00Z","isCrossRepository":false},
	{"number":8,"headRefName":"other","headRefOid":"bbb","url":"https://github.com/o/r/pull/8","createdAt":"2026-11-26T20:00:00Z","isCrossRepository":false}]`
	trees := "worktree /r/feat\nHEAD aaa\nbranch refs/heads/feat\n\nworktree /r/other\nHEAD bbb\nbranch refs/heads/other\n"
	_, log := standIns(m, prs, trees, true)
	m.outsideSync()
	// The run's log names pull request 7 only (8 is another session's).
	logPath := filepath.Join(t.TempDir(), "2026-11-26-decisions.md")
	if err := os.WriteFile(logPath, []byte("PR: https://github.com/o/r/pull/7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := autopilot.State{Run: "r1", Phase: autopilot.PhaseOn, Started: started, Briefed: started, Log: logPath, Target: autopilot.Target{Cwd: "/r"}}
	m.outsideOnPRs(run, false)
	m.outsideOnPRs(run, true) // the run's end asks once more
	waitFor(t, func() bool {
		m.outsideDrain()
		o := &m.outside
		o.mu.Lock()
		defer o.mu.Unlock()
		_, posts := log.snapshot()
		return len(posts) >= 1 && !o.prRunning
	})
	time.Sleep(50 * time.Millisecond)
	if _, posts := log.snapshot(); len(posts) != 1 || !strings.HasPrefix(posts[0], "Arbor review (Codex) <!-- arbor-review:aaa -->|7") {
		t.Errorf("posts %v", posts)
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if strings.Count(string(data), "posted on o/r#7") != 1 {
		t.Errorf("daily log:\n%s", data)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// ---- the decisions-log read and its flag ----

func (l *leadEnv) writeDecisions(t *testing.T, text string) {
	t.Helper()
	dir := filepath.Join(l.e().a.Path, ".arbor-autopilot")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-11-25-decisions.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (l *leadEnv) e() *deskEnv { return l.deskEnv }

func (l *leadEnv) readTick(t *testing.T) {
	t.Helper()
	l.clock.jump(outsideReadEvery + time.Second)
	l.m.outside.readBusy = false
	cmd := l.m.outsideTick()
	if cmd == nil {
		return
	}
	l.m.Update(cmd())
}

func (l *leadEnv) refreshFlags() {
	items, note := inboxview.ReadFlags(l.m.ws)
	l.m.inbox.TakeFlags(items, note)
}

func TestDecisionsReadOncePerDayFlagsOnlyAnAnswerAndXDismisses(t *testing.T) {
	l := newLeadEnv(t)
	m := l.m
	stub := &stubCodex{answer: "NONE"}
	useCodex(t, stub)
	m.outside.live = true
	l.writeDecisions(t, "DECISION: used a global mutex because the race was hard to find")
	l.readTick(t)
	if stub.turns() != 1 {
		t.Fatalf("%d reads", stub.turns())
	}
	if o := stub.execs[0]; o.Sandbox != "read-only" || !strings.HasPrefix(o.Prompt, outsidecheck.Prompt) || !strings.Contains(o.Prompt, "global mutex") {
		t.Errorf("exec %+v", o)
	}
	l.refreshFlags()
	for _, it := range m.inboxItems() {
		if strings.HasPrefix(it.ID, "codex:") {
			t.Fatalf("NONE made a flag: %+v", it)
		}
	}
	// The same day: not again, in this window or by a poll that comes later.
	l.readTick(t)
	if stub.turns() != 1 {
		t.Fatalf("read twice in a day: %d", stub.turns())
	}
	// The next day: an answer becomes a flag, and a second window on the same
	// home (the file's record) would not read it again.
	l.clock.jump(24 * time.Hour)
	stub.answer = "- used a global mutex: it hides the race instead of fixing it\n- skipped the migration test"
	l.readTick(t)
	if stub.turns() != 2 {
		t.Fatalf("%d reads the next day", stub.turns())
	}
	l.refreshFlags()
	var flag inboxview.Item
	for _, it := range m.inboxItems() {
		if strings.HasPrefix(it.ID, "codex:") {
			flag = it
		}
	}
	if flag.ID == "" || flag.Short != "Codex questions 2 of boss's decisions" || flag.Kind != inboxview.KindFlag || !strings.Contains(flag.Body, "skipped the migration test") {
		t.Fatalf("flag %+v", flag)
	}
	// Enter shows the answer; Esc closes; x dismisses.
	m.inbox.Open = true
	m.inbox.Point(flag.ID)
	press(m, "enter")
	if m.one.overlay != ovRequest {
		t.Fatalf("Enter opened %v", m.one.overlay)
	}
	if text := m.requestText(100, 20); !strings.Contains(text, "hides the race instead of fixing it") || !strings.Contains(text, "Codex questions 2 of boss's decisions") {
		t.Errorf("details:\n%s", text)
	}
	press(m, "y") // nothing to approve here
	if m.one.overlay != ovRequest {
		t.Error("y closed a details panel that has nothing to answer")
	}
	press(m, "esc")
	if m.one.overlay != ovNone {
		t.Fatal("Esc did not close the details")
	}
	m.inbox.Point(flag.ID)
	if cmd := pressCmd(m, "x"); cmd != nil {
		cmd()
	}
	for _, it := range m.inboxItems() {
		if strings.HasPrefix(it.ID, "codex:") {
			t.Fatalf("x did not dismiss the flag: %+v", it)
		}
	}
	// The answer is kept under the Arbor home, bounded.
	if _, err := os.Stat(filepath.Join(m.ws.Home(), workspace.CodexReadsFile)); err != nil {
		t.Errorf("no answer file: %v", err)
	}
}

func TestDecisionsReadAndReviewsShareTheCapAndAreSwitchedBySettings(t *testing.T) {
	l := newLeadEnv(t)
	m := l.m
	stub := &stubCodex{answer: "NONE"}
	useCodex(t, stub)
	m.outside.live = true
	l.writeDecisions(t, "DECISION: x")
	// The day's one check went to a review: the read says why it did not run.
	m.keys.settings.CodexChecks = 1
	if ok, _, _ := m.ws.TakeOutsideCheck(m.oneNow(), 1); !ok {
		t.Fatal("setup")
	}
	l.readTick(t)
	if stub.turns() != 0 {
		t.Fatal("the read ignored the cap")
	}
	data, _ := os.ReadFile(filepath.Join(m.ws.Home(), "log", time.Now().Format("2006-01-02")+".md"))
	if !strings.Contains(string(data), "decisions skipped: Codex cap reached") {
		t.Errorf("the skip was not said in the daily log:\n%s", data)
	}
	// "Codex decisions-log read" off: no read even with checks left.
	m.keys.settings.CodexChecks = 6
	m.keys.settings.CodexReadOff = true
	l.readTick(t)
	if stub.turns() != 0 {
		t.Error("the read ran with its row off")
	}
}

// The autopilot's asks never pile up behind a slow look: one runs, one waits.
func TestAutopilotAsksAreBounded(t *testing.T) {
	l := newLeadEnv(t)
	m := l.m
	m.keys.settings.CodexAutoReviewOff = false
	useCodex(t, &stubCodex{})
	env, _ := standIns(m, "[]", "", true)
	m.outsideSync()
	// Five asks while a look is blocked: at most the running one and one waiting.
	logPath := filepath.Join(t.TempDir(), "2026-11-26-decisions.md")
	if err := os.WriteFile(logPath, []byte("PR: https://github.com/o/r/pull/7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	looks := 0
	release := make(chan struct{})
	env.GH = func(context.Context, string, ...string) ([]byte, error) {
		mu.Lock()
		looks++
		mu.Unlock()
		<-release
		return []byte("[]"), nil
	}
	run := autopilot.State{Run: "r1", Phase: autopilot.PhaseOn, Started: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Log: logPath, Target: autopilot.Target{Cwd: "/r"}}
	for range 5 {
		m.outsideOnPRs(run, false)
	}
	close(release)
	waitFor(t, func() bool { m.outside.mu.Lock(); defer m.outside.mu.Unlock(); return !m.outside.prRunning })
	mu.Lock()
	defer mu.Unlock()
	if looks != 2 {
		t.Errorf("%d looks for five asks, want 2", looks)
	}
}
