package outsidecheck

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/autopilot"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests use a temp Arbor home, a fake Codex and fake review runners.
// Nothing here reaches a real Codex, Claude, gh or git.

type fakeCodex struct {
	mu        sync.Mutex
	missing   bool
	limits    codexcli.Limits
	limitsErr error
	answer    string
	execErr   error
	execs     []codexcli.ExecOptions
	limitRead int
}

func (f *fakeCodex) Available() bool { return !f.missing }

func (f *fakeCodex) Limits(context.Context) (codexcli.Limits, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limitRead++
	return f.limits, f.limitsErr
}

func (f *fakeCodex) Exec(_ context.Context, o codexcli.ExecOptions) (codexcli.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.execs = append(f.execs, o)
	if f.execErr != nil {
		return codexcli.Result{}, f.execErr
	}
	return codexcli.Result{Text: f.answer}, nil
}

type postCall struct {
	body   string
	number int
	dir    string
}

type rig struct {
	t      *testing.T
	env    *Env
	ws     *workspace.Workspace
	codex  *fakeCodex
	now    time.Time
	cfg    Config
	claude bool // a Claude role is set

	mu      sync.Mutex
	ran     []string // the roles' names, in the order reviews ran
	posts   []postCall
	onceErr map[string]error // by role name
	gh      func(args []string) ([]byte, error)
	trees   string // what git worktree list prints
	status  string // what git status --porcelain prints
	postErr error  // what the next posts fail with
	marked  bool   // a comment with the marker is on the pull request
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, ws: workspace.Open(t.TempDir()), codex: &fakeCodex{}, now: time.Date(2026, 11, 26, 10, 0, 0, 0, time.Local),
		cfg: Config{Limit: 6, AutoReview: true, Read: true}, claude: true, onceErr: map[string]error{}}
	r.env = &Env{
		WS:     r.ws,
		Config: func() Config { return r.cfg },
		Now:    func() time.Time { return r.now },
		Codex:  func() Codex { return r.codex },
		ClaudeRole: func() (workspace.Role, bool) {
			return workspace.Role{Name: "Reviewer", Backend: workspace.BackendClaudeCode}, r.claude
		},
		Once: func(_ context.Context, _ review.Target, role workspace.Role) (string, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.ran = append(r.ran, role.Name)
			if err := r.onceErr[role.Name]; err != nil {
				return "", err
			}
			return "findings of " + role.Name, nil
		},
		Post: func(_ context.Context, dir string, number int, body string) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.postErr != nil {
				return r.postErr
			}
			r.posts = append(r.posts, postCall{body: body, number: number, dir: dir})
			return nil
		},
		Marked: func(context.Context, string, int, string) (bool, error) { return r.marked, nil },
		FindPR: func(context.Context, string) (int, string, string, error) { return 7, "o/r", "aaa", nil },
		GH:     func(_ context.Context, _ string, args ...string) ([]byte, error) { return r.gh(args) },
		Git: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			if len(args) > 0 && args[0] == "status" {
				return []byte(r.status), nil
			}
			return []byte(r.trees), nil
		},
		Resolve: func(_ context.Context, dir string) (review.Target, error) {
			return review.Target{Dir: dir, Branch: filepath.Base(dir), Base: "origin/main"}, nil
		},
	}
	return r
}

var target = review.Target{Dir: "/work/a", Branch: "arbor/a", Base: "main"}

func (r *rig) review(key string) (string, error) {
	return r.env.Review(context.Background(), key, "aaa", target)
}

func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return l }

func TestUnderTheCapTheReviewRunsOnCodexWithItsHeader(t *testing.T) {
	r := newRig(t)
	got, err := r.review("pr:a@1")
	if err != nil {
		t.Fatal(err)
	}
	if firstLine(got) != "Arbor review (Codex) <!-- arbor-review:aaa -->" || !strings.Contains(got, "findings of Codex") {
		t.Errorf("comment %q", got)
	}
	if strings.Join(r.ran, ",") != "Codex" || r.ws.OutsideUsed(r.now) != 1 {
		t.Errorf("ran %v, used %d", r.ran, r.ws.OutsideUsed(r.now))
	}
}

func TestClaudeFallbackSaysWhy(t *testing.T) {
	cases := []struct {
		name   string
		setup  func(r *rig)
		header string
	}{
		{"cap reached", func(r *rig) {
			r.cfg.Limit = 1
			if ok, _, _ := r.ws.TakeOutsideCheck(r.now, 1); !ok {
				t.Fatal("setup")
			}
		}, "Arbor review (Claude, Codex cap reached)"},
		{"near its limit", func(r *rig) {
			r.codex.limits = codexcli.Limits{Secondary: &codexcli.Window{UsedPercent: 90, Minutes: 10080}}
		}, "Arbor review (Claude, Codex near its plan limit)"},
		{"just under the limit", func(r *rig) {
			r.codex.limits = codexcli.Limits{Primary: &codexcli.Window{UsedPercent: 89}}
		}, "Arbor review (Codex)"},
		{"codex missing", func(r *rig) { r.codex.missing = true }, "Arbor review (Claude, Codex not installed)"},
		{"checks off", func(r *rig) { r.cfg.Limit = 0 }, "Arbor review (Claude, Codex checks off)"},
		{"codex fails", func(r *rig) { r.onceErr["Codex"] = errors.New("boom") }, "Arbor review (Claude, Codex did not run)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			c.setup(r)
			got, err := r.review("pr:a@1")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(firstLine(got), c.header+" <!-- arbor-review:") {
				t.Errorf("header %q, want %q", firstLine(got), c.header)
			}
			wantRole := "Reviewer"
			if c.header == "Arbor review (Codex)" {
				wantRole = "Codex"
			}
			if !strings.Contains(got, "findings of "+wantRole) {
				t.Errorf("wrong reviewer: %q", got)
			}
		})
	}
}

func TestNoClaudeRoleAndNoCodexSkipsWithAReason(t *testing.T) {
	r := newRig(t)
	r.claude, r.codex.missing = false, true
	_, err := r.review("pr:a@1")
	var sk *Skipped
	if !errors.As(err, &sk) || !strings.Contains(sk.Why, "no Claude review identity") || len(r.ran) != 0 {
		t.Fatalf("err %v, ran %v", err, r.ran)
	}
	// With Codex under the cap the missing role does not matter.
	r2 := newRig(t)
	r2.claude = false
	if got, err := r2.review("pr:a@1"); err != nil || !strings.HasPrefix(firstLine(got), "Arbor review (Codex) ") {
		t.Errorf("%q %v", got, err)
	}
}

func TestOneReviewPerHeadCommit(t *testing.T) {
	r := newRig(t)
	if _, err := r.review("pr:a@1"); err != nil {
		t.Fatal(err)
	}
	_, err := r.review("pr:a@1")
	var sk *Skipped
	if !errors.As(err, &sk) || !strings.Contains(sk.Why, "already") || len(r.ran) != 1 {
		t.Fatalf("a second review of the same head: %v, ran %v", err, r.ran)
	}
	if _, err := r.review("pr:a@2"); err != nil || len(r.ran) != 2 {
		t.Errorf("a new head was not reviewed: %v %v", err, r.ran)
	}
	// Another Arbor window on the same home sees the same record.
	other := newRig(t)
	other.ws = r.ws
	other.env.WS = r.ws
	if _, err := other.review("pr:a@2"); !errors.As(err, &sk) || len(other.ran) != 0 {
		t.Errorf("the second window reviewed it again: %v", err)
	}
}

func TestAutoReviewOffReviewsNothing(t *testing.T) {
	r := newRig(t)
	r.cfg.AutoReview = false
	_, err := r.review("pr:a@1")
	var sk *Skipped
	if !errors.As(err, &sk) || len(r.ran) != 0 {
		t.Fatalf("%v %v", err, r.ran)
	}
	if r.ws.OutsideReviewed("pr:a@1", r.now) {
		t.Error("an off review claimed the head")
	}
}

func TestTheCapIsSharedByTwoWindowsAndResetsAtMidnight(t *testing.T) {
	home := t.TempDir()
	a, b := workspace.Open(home), workspace.Open(home)
	day := time.Date(2026, 11, 26, 23, 0, 0, 0, time.Local)
	for i, w := range []*workspace.Workspace{a, b, a} {
		ok, used, err := w.TakeOutsideCheck(day, 3)
		if err != nil || !ok || used != i+1 {
			t.Fatalf("take %d: %v %v %v", i, ok, used, err)
		}
	}
	if ok, _, _ := b.TakeOutsideCheck(day, 3); ok {
		t.Error("a fourth check was allowed at a cap of 3")
	}
	if ok, _, _ := a.TakeOutsideCheck(day.Add(59*time.Minute), 3); ok {
		t.Error("the cap reset before midnight")
	}
	next := time.Date(2026, 11, 27, 0, 1, 0, 0, time.Local)
	if used := b.OutsideUsed(next); used != 0 {
		t.Errorf("used %d after midnight", used)
	}
	if ok, used, _ := b.TakeOutsideCheck(next, 3); !ok || used != 1 {
		t.Errorf("after midnight %v %d", ok, used)
	}
	// A cap of 0 is off.
	if ok, _, _ := a.TakeOutsideCheck(next, 0); ok {
		t.Error("a cap of 0 allowed a check")
	}
	// The file holds only counts and keys.
	data, _ := os.ReadFile(filepath.Join(home, workspace.OutsideCheckFile))
	if len(data) == 0 {
		t.Error("no file")
	}
}

func TestChooseUsesNothingWhenCodexAnswersTooMuch(t *testing.T) {
	r := newRig(t)
	r.cfg.Limit = 2
	for i := range 2 {
		if c := r.env.Choose(context.Background()); !c.Codex {
			t.Fatalf("check %d: %+v", i, c)
		}
	}
	reads := r.codex.limitRead
	if c := r.env.Choose(context.Background()); c.Codex || c.Why != WhyCap {
		t.Errorf("past the cap: %+v", c)
	}
	if r.codex.limitRead != reads {
		t.Error("Codex was asked for its limits although the cap was used up")
	}
}

// ---- the autopilot's pull requests ----

const prList = `[
 {"number":7,"headRefName":"feat","headRefOid":"aaa","url":"https://github.com/o/r/pull/7","createdAt":"2026-11-26T20:00:00Z","isCrossRepository":false},
 {"number":8,"headRefName":"old","headRefOid":"bbb","url":"https://github.com/o/r/pull/8","createdAt":"2026-11-20T20:00:00Z","isCrossRepository":false},
 {"number":9,"headRefName":"fork","headRefOid":"ccc","url":"https://github.com/o/r/pull/9","createdAt":"2026-11-26T21:00:00Z","isCrossRepository":true},
 {"number":10,"headRefName":"nofolder","headRefOid":"ddd","url":"https://github.com/o/r/pull/10","createdAt":"2026-11-26T21:00:00Z","isCrossRepository":false},
 {"number":11,"headRefName":"other","headRefOid":"eee","url":"https://github.com/o/r/pull/11","createdAt":"2026-11-26T21:00:00Z","isCrossRepository":false},
 {"number":12,"headRefName":"ahead","headRefOid":"fff","url":"https://github.com/o/r/pull/12","createdAt":"2026-11-26T21:00:00Z","isCrossRepository":false},
 {"number":13,"headRefName":"elsewhere","headRefOid":"ggg","url":"https://github.com/o/r/pull/13","createdAt":"2026-11-26T21:00:00Z","isCrossRepository":false}
]`

const trees = "worktree /repo\nHEAD 111\nbranch refs/heads/main\n\n" +
	"worktree /repo/.claude/worktrees/feat\nHEAD aaa\nbranch refs/heads/feat\n\n" +
	"worktree /repo/.claude/worktrees/old\nHEAD bbb\nbranch refs/heads/old\n\n" +
	"worktree /repo/.claude/worktrees/fork\nHEAD ccc\nbranch refs/heads/fork\n\n" +
	"worktree /repo/.claude/worktrees/other\nHEAD eee\nbranch refs/heads/other\n\n" +
	"worktree /repo/.claude/worktrees/ahead\nHEAD zzz\nbranch refs/heads/ahead\n\n" +
	"worktree /somewhere/else/elsewhere\nHEAD ggg\nbranch refs/heads/elsewhere\n"

// runWithLog is a run in /repo whose decisions log names these pull requests
// (one "PR:" line each), written after the run began.
func (r *rig) runWithLog(urls ...string) autopilot.State {
	r.t.Helper()
	s := runState("/repo")
	s.Log = filepath.Join(r.t.TempDir(), "2026-11-26-decisions.md")
	text := "DECISION: x\n"
	for _, u := range urls {
		text += "PR: " + u + "\n"
	}
	if err := os.WriteFile(s.Log, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
	return s
}

func pr(n int) string { return fmt.Sprintf("https://github.com/o/r/pull/%d", n) }

func (r *rig) prRig() {
	r.trees = trees
	r.gh = func(args []string) ([]byte, error) { return []byte(prList), nil }
}

func TestAutopilotReviewsOnlyThePullRequestsTheRunNamed(t *testing.T) {
	r := newRig(t)
	r.prRig()
	// #11 is the owner's, new, in this repo and under the agent's folder, but
	// another session's: the run's log does not name it. #8 is older than the
	// run, #9 a fork's, #10 has no folder, #13's folder is outside the agent's,
	// and #12's folder is ahead of what was pushed.
	run := r.runWithLog(pr(7), pr(8), pr(9), pr(10), pr(12), pr(13))
	out := r.env.ReviewPRs(context.Background(), run)
	if len(r.posts) != 1 || r.posts[0].number != 7 || !strings.HasPrefix(r.posts[0].body, "Arbor review (Codex) <!-- arbor-review:aaa -->") || !strings.HasSuffix(r.posts[0].dir, "/feat") {
		t.Fatalf("posts %+v (events %v)", r.posts, out.Events)
	}
	if len(out.Events) != 1 || !strings.Contains(out.Events[0], "posted on o/r#7") {
		t.Errorf("events %v", out.Events)
	}
	// A run whose log names nothing reviews nothing, and does not even ask gh.
	asked := false
	r.gh = func([]string) ([]byte, error) { asked = true; return []byte(prList), nil }
	r.env.ReviewPRs(context.Background(), r.runWithLog())
	if asked || len(r.posts) != 1 {
		t.Errorf("a run that named none: asked %v, posts %d", asked, len(r.posts))
	}
}

func TestAutopilotLogMustBeAPlainFileWrittenAfterTheRunBegan(t *testing.T) {
	r := newRig(t)
	r.prRig()
	run := r.runWithLog(pr(7))
	old := run.Started.Add(-time.Hour)
	if err := os.Chtimes(run.Log, old, old); err != nil {
		t.Fatal(err)
	}
	r.env.ReviewPRs(context.Background(), run)
	if len(r.posts) != 0 {
		t.Errorf("a log from before the run named a pull request: %+v", r.posts)
	}
	// A link in its place is refused.
	real := filepath.Join(t.TempDir(), "real.md")
	if err := os.WriteFile(real, []byte("PR: "+pr(7)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "2026-11-26-decisions.md")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	run.Log = link
	if got := NamedPRs(run); len(got) != 0 {
		t.Errorf("a linked log was read: %v", got)
	}
}

func TestAutopilotReviewsOnlyThePushedHeadAndCleanWorktrees(t *testing.T) {
	r := newRig(t)
	r.prRig()
	run := r.runWithLog(pr(7), pr(12))
	// Unpushed commits (#12) and then uncommitted files (#7): not reviewed,
	// nothing recorded, so a later look still can.
	r.status = " M f.go\n"
	r.env.ReviewPRs(context.Background(), run)
	if len(r.posts) != 0 || len(r.ran) != 0 || r.ws.OutsideReviewed(Key("o/r", 7, "aaa"), r.now) || r.ws.OutsideReviewed(Key("o/r", 12, "fff"), r.now) {
		t.Fatalf("posts %+v ran %v", r.posts, r.ran)
	}
	r.status = ""
	r.env.ReviewPRs(context.Background(), run)
	if len(r.posts) != 1 || r.posts[0].number != 7 {
		t.Fatalf("after cleaning up: %+v", r.posts)
	}
	r.env.ReviewPRs(context.Background(), run)
	if len(r.posts) != 1 {
		t.Fatalf("the same head twice: %+v", r.posts)
	}
	// A new pushed head is reviewed once.
	r.gh = func([]string) ([]byte, error) {
		return []byte(strings.Replace(prList, `"headRefOid":"aaa"`, `"headRefOid":"a2"`, 1)), nil
	}
	r.trees = strings.Replace(trees, "HEAD aaa", "HEAD a2", 1)
	r.env.ReviewPRs(context.Background(), run)
	r.env.ReviewPRs(context.Background(), run)
	if len(r.posts) != 2 || !strings.Contains(r.posts[1].body, "arbor-review:a2") {
		t.Fatalf("posts %+v", r.posts)
	}
}

func TestAHeadReviewedOnceIsNotReviewedAgainByTheAutopilot(t *testing.T) {
	r := newRig(t)
	r.prRig()
	// An earlier review claimed pull request 7 at head aaa.
	if _, err := r.env.Review(context.Background(), Key("o/r", 7, "aaa"), "aaa", target); err != nil {
		t.Fatal(err)
	}
	r.env.ReviewPRs(context.Background(), r.runWithLog(pr(7)))
	if len(r.posts) != 0 || len(r.ran) != 1 {
		t.Errorf("the autopilot reviewed a head again: posts %+v ran %v", r.posts, r.ran)
	}
}

func TestAMarkerOnThePullRequestStopsTheReviewBeforeItRuns(t *testing.T) {
	r := newRig(t)
	r.prRig()
	r.marked = true
	r.env.ReviewPRs(context.Background(), r.runWithLog(pr(7)))
	if len(r.posts) != 0 || len(r.ran) != 0 || r.ws.OutsideUsed(r.now) != 0 {
		t.Errorf("posts %+v ran %v used %d", r.posts, r.ran, r.ws.OutsideUsed(r.now))
	}
}

func TestAFailedPostKeepsTheReviewTriesOnceMoreAndNeverReviewsAgain(t *testing.T) {
	r := newRig(t)
	r.prRig()
	r.postErr = errors.New("network down")
	run := r.runWithLog(pr(7))
	out := r.env.ReviewPRs(context.Background(), run)
	if len(r.ran) != 1 || len(r.posts) != 0 || len(out.Events) != 1 || !strings.Contains(out.Events[0], "will try once more") {
		t.Fatalf("ran %v events %v", r.ran, out.Events)
	}
	// The next look posts the same findings: no second review, no Claude.
	r.postErr = nil
	out = r.env.ReviewPRs(context.Background(), run)
	if len(r.ran) != 1 || len(r.posts) != 1 || !strings.HasPrefix(r.posts[0].body, "Arbor review (Codex) ") || !strings.Contains(r.posts[0].body, "findings of Codex") {
		t.Fatalf("ran %v posts %+v events %v", r.ran, r.posts, out.Events)
	}
	// Failing twice gives up, once, with a log line, and the review is not run again.
	r2 := newRig(t)
	r2.prRig()
	r2.postErr = errors.New("network down")
	run2 := r2.runWithLog(pr(7))
	r2.env.ReviewPRs(context.Background(), run2)
	out = r2.env.ReviewPRs(context.Background(), run2)
	if len(out.Events) != 1 || !strings.Contains(out.Events[0], "gave up") {
		t.Fatalf("events %v", out.Events)
	}
	r2.postErr = nil
	r2.env.ReviewPRs(context.Background(), run2)
	if len(r2.ran) != 1 || len(r2.posts) != 0 {
		t.Errorf("after giving up: ran %v posts %+v", r2.ran, r2.posts)
	}
}

func TestAutopilotFallsBackToClaudeAtTheCap(t *testing.T) {
	r := newRig(t)
	r.prRig()
	r.cfg.Limit = 1
	r.ws.TakeOutsideCheck(r.now, 1)
	r.env.ReviewPRs(context.Background(), r.runWithLog(pr(7)))
	if len(r.posts) != 1 || !strings.HasPrefix(r.posts[0].body, "Arbor review (Claude, Codex cap reached) ") || r.ran[0] != "Reviewer" {
		t.Fatalf("posts %+v", r.posts)
	}
}

func TestAutopilotSkipsWithANoticeWithoutAClaudeRole(t *testing.T) {
	r := newRig(t)
	r.prRig()
	r.claude, r.codex.missing = false, true
	out := r.env.ReviewPRs(context.Background(), r.runWithLog(pr(7)))
	if len(r.posts) != 0 || len(out.Notices) != 1 || !strings.Contains(out.Notices[0], "no Claude review identity") {
		t.Fatalf("posts %+v, notices %v, events %v", r.posts, out.Notices, out.Events)
	}
}

func TestAutopilotOffWhenAutoReviewIsOff(t *testing.T) {
	r := newRig(t)
	r.prRig()
	r.cfg.AutoReview = false
	called := false
	r.gh = func(args []string) ([]byte, error) { called = true; return []byte(prList), nil }
	r.env.ReviewPRs(context.Background(), r.runWithLog(pr(7)))
	if called || len(r.posts) != 0 {
		t.Errorf("gh asked %v, posts %+v", called, r.posts)
	}
}

// ---- the decisions-log read ----

func writeLog(t *testing.T, dir, name, text string) {
	t.Helper()
	d := filepath.Join(dir, ".arbor-autopilot")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func lead(dir string) LeadLog {
	return LeadLog{ProjectID: "p1", Project: "web", Lead: "boss", Dirs: []string{dir}}
}

func TestDecisionsReadOncePerDayAndNoneMakesNoFlag(t *testing.T) {
	r := newRig(t)
	dir := t.TempDir()
	writeLog(t, dir, "2026-11-25-decisions.md", "old decision")
	writeLog(t, dir, "2026-11-26-decisions.md", "DECISION: dropped the cache table")
	// The newest file is the one sent.
	if err := os.Chtimes(filepath.Join(dir, ".arbor-autopilot", "2026-11-25-decisions.md"), r.now.Add(-48*time.Hour), r.now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.codex.answer = "NONE"
	ev := r.env.ReadDecisions(context.Background(), lead(dir))
	if len(r.codex.execs) != 1 || len(ev) != 1 {
		t.Fatalf("execs %d events %v", len(r.codex.execs), ev)
	}
	o := r.codex.execs[0]
	if o.Sandbox != "read-only" || !o.Ephemeral || !o.SkipGitCheck || !o.DisableShell || !strings.HasPrefix(o.Prompt, Prompt+"\n\n") ||
		!strings.Contains(o.Prompt, "dropped the cache table") || strings.Contains(o.Prompt, "old decision") {
		t.Errorf("exec %+v", o)
	}
	if !strings.HasPrefix(o.Dir, r.ws.Home()) {
		t.Errorf("scratch folder %q is outside the Arbor home", o.Dir)
	}
	if _, err := os.Stat(o.Dir); err == nil {
		t.Error("the scratch folder was left behind")
	}
	reads, _ := r.ws.CodexReads()
	if reads["p1"].Count != 0 || reads["p1"].Answer != "" {
		t.Errorf("NONE left an answer: %+v", reads["p1"])
	}
	// Once a day: not again, later the same day, in this or another window.
	r.now = r.now.Add(5 * time.Hour)
	r.env.ReadDecisions(context.Background(), lead(dir))
	if len(r.codex.execs) != 1 || r.ws.OutsideUsed(r.now) != 1 {
		t.Errorf("read twice in a day: %d, used %d", len(r.codex.execs), r.ws.OutsideUsed(r.now))
	}
	// The next day it is read again, and an answer is kept.
	r.now = r.now.Add(24 * time.Hour)
	r.codex.answer = "- chose X over Y: it drops data\n- skipped the migration test"
	r.env.ReadDecisions(context.Background(), lead(dir))
	reads, _ = r.ws.CodexReads()
	if len(r.codex.execs) != 2 || reads["p1"].Count != 2 || !strings.Contains(reads["p1"].Answer, "drops data") || reads["p1"].Lead != "boss" {
		t.Errorf("reads %+v, execs %d", reads["p1"], len(r.codex.execs))
	}
}

func TestDecisionsReadSkipsWithAReasonAndCostsNothingWithoutALog(t *testing.T) {
	r := newRig(t)
	dir := t.TempDir()
	if ev := r.env.ReadDecisions(context.Background(), lead(dir)); len(ev) != 0 || r.ws.OutsideUsed(r.now) != 0 || len(r.codex.execs) != 0 {
		t.Errorf("no log: events %v used %d", ev, r.ws.OutsideUsed(r.now))
	}
	writeLog(t, dir, "2026-11-26-decisions.md", "x")
	r.cfg.Limit = 1
	r.ws.TakeOutsideCheck(r.now, 1) // a review used the day's check
	ev := r.env.ReadDecisions(context.Background(), lead(dir))
	if len(ev) != 1 || !strings.Contains(ev[0], "skipped: Codex cap reached") || len(r.codex.execs) != 0 {
		t.Errorf("capped: %v", ev)
	}
	r.cfg.Limit = 6
	r.codex.limits = codexcli.Limits{Primary: &codexcli.Window{UsedPercent: 95}}
	if ev := r.env.ReadDecisions(context.Background(), lead(dir)); len(ev) != 1 || !strings.Contains(ev[0], WhyNear) {
		t.Errorf("near limit: %v", ev)
	}
	r.codex.limits = codexcli.Limits{}
	r.cfg.Read = false
	if ev := r.env.ReadDecisions(context.Background(), lead(dir)); len(ev) != 0 || len(r.codex.execs) != 0 {
		t.Errorf("read off: %v", ev)
	}
}

func TestDecisionsReadSpendsNothingForALogThatIsEmptyOrALink(t *testing.T) {
	r := newRig(t)
	dir := t.TempDir()
	writeLog(t, dir, "2026-11-26-decisions.md", "  \n")
	if ev := r.env.ReadDecisions(context.Background(), lead(dir)); len(ev) != 0 || r.ws.OutsideUsed(r.now) != 0 || r.ws.DecisionsReadToday("p1", r.now) {
		t.Errorf("empty log: %v used %d", ev, r.ws.OutsideUsed(r.now))
	}
	// A link where the log should be is never read.
	dir2 := t.TempDir()
	real := filepath.Join(t.TempDir(), "secret.md")
	os.WriteFile(real, []byte("secret"), 0o644)
	if err := os.MkdirAll(filepath.Join(dir2, ".arbor-autopilot"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(dir2, ".arbor-autopilot", "2026-11-26-decisions.md")); err != nil {
		t.Fatal(err)
	}
	r.env.ReadDecisions(context.Background(), lead(dir2))
	if len(r.codex.execs) != 0 || r.ws.OutsideUsed(r.now) != 0 {
		t.Errorf("a linked log was sent: %d execs", len(r.codex.execs))
	}
	if _, _, err := readPlain(filepath.Join(dir2, ".arbor-autopilot", "2026-11-26-decisions.md"), 100); err == nil {
		t.Error("readPlain followed a link")
	}
}

func TestIsNoneAndCount(t *testing.T) {
	for _, s := range []string{"NONE", " none. ", "**NONE**", "None!"} {
		if !IsNone(s) {
			t.Errorf("%q is none", s)
		}
	}
	for _, s := range []string{"- NONE of them are fine except one", "NONE, but x"} {
		if IsNone(s) {
			t.Errorf("%q is not none", s)
		}
	}
	if n := CountQuestions("1. a\n2) b\n* c\nplain"); n != 3 {
		t.Errorf("count %d", n)
	}
	if n := CountQuestions("one paragraph"); n != 1 {
		t.Errorf("count %d", n)
	}
}
