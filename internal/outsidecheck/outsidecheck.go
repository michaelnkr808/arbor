// Package outsidecheck is Codex as the outside check.
//
// The idea in plain words: every agent in Arbor is Claude, so they share blind
// spots. When you have a Codex plan, Arbor uses it, within a daily cap, as a
// second opinion in two places: an automatic review of the pull requests
// Arbor's own machinery opens (an autopilot run), and a
// once-a-day read of each lead's decisions log that flags what Codex
// disagrees with. A Codex that is missing, capped or near its plan's limit
// never blocks anything: the review falls back to your Claude reviewer and its
// first line says why.
//
// The outside checker is a choice in Settings (keys.Settings.Checker): Codex,
// the owner's own command (any program that reads a prompt on stdin and
// prints a review, run without a shell; custom.go) or off. The same choice
// serves arbor check (check.go), a review a lead asks for by hand.
//
// The daily count is one small locked file in the Arbor home (workspace's
// outside-check.json), shared by every Arbor window and reset at local
// midnight. Nothing here draws, and the programs it runs (Codex, gh, git, the
// review itself) come in through Env, so every rule is tested with stand-ins.
package outsidecheck

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// NearLimit is the share of a Codex usage window from which the plan counts
// as near its limit and Codex is left alone.
const NearLimit = 90

// ErrNoClaudeRole means no Claude review role is set, so a review that cannot
// use Codex has nowhere to run.
var ErrNoClaudeRole = errors.New("no Claude review identity is set (Settings, Identities)")

// Config is the Settings rows, read at the time of each use.
type Config struct {
	Limit      int  // outside checks per day; 0 is off
	AutoReview bool // review the pull requests the autopilot opens
	Read       bool // read the leads' decisions logs
	// Checker is who checks: keys.CheckerCodex ("" too), keys.CheckerCustom
	// (Command) or keys.CheckerOff.
	Checker string
	// Command is the custom checker's words (argv), run without a shell.
	Command []string
	// Allow are the secret-looking variables the custom checker may read.
	Allow []string
}

// ConfigFrom is the Config of the saved settings.
func ConfigFrom(s keys.Settings) Config {
	return Config{Limit: s.CodexChecksPerDay(), AutoReview: s.CodexAutoReview(), Read: s.CodexRead(),
		Checker: s.Checker(), Command: slices.Clone(s.OutsideCommand), Allow: slices.Clone(s.OutsideCheckerEnv)}
}

// Codex is the part of the Codex client the outside check uses.
type Codex interface {
	Available() bool
	Limits(ctx context.Context) (codexcli.Limits, error)
	Exec(ctx context.Context, o codexcli.ExecOptions) (codexcli.Result, error)
}

// Env is everything the outside check reads and calls.
type Env struct {
	WS     *workspace.Workspace
	Config func() Config
	Now    func() time.Time // nil is time.Now
	Codex  func() Codex     // nil is codexcli.New()

	// ClaudeRole is the owner's default Claude reviewer role (the first
	// review role on the Claude Code backend, the built-in Reviewer first);
	// false when there is none.
	ClaudeRole func() (workspace.Role, bool)
	// Once runs one review of the target on the role and gives back the
	// findings (review.RunOnce).
	Once func(ctx context.Context, t review.Target, role workspace.Role) (string, error)
	// Post posts body as one comment on pull request number of the repository
	// in dir (review.PostComment). Marked reports whether a comment of the
	// pull request already holds the marker (review.MarkedAlready). FindPR
	// finds the open pull request of the branch checked out in dir
	// (review.FindOpenPR).
	Post   func(ctx context.Context, dir string, number int, body string) error
	Marked func(ctx context.Context, dir string, number int, marker string) (bool, error)
	FindPR func(ctx context.Context, dir string) (number int, repo, head string, err error)

	mu      sync.Mutex
	pending map[string]*pendingPost

	// The programs the autopilot's pull request detection asks: gh and git in
	// a folder (review.GHOutput, review.GitOutput) and the target of a
	// folder (review.ResolveTarget).
	GH      func(ctx context.Context, dir string, args ...string) ([]byte, error)
	Git     func(ctx context.Context, dir string, args ...string) ([]byte, error)
	Resolve func(ctx context.Context, dir string) (review.Target, error)

	// Custom runs the custom checker: argv in dir, with the secret-looking
	// variables removed except allow, stdin on its standard input, its
	// standard output back (nil is RunCommand). LookPath finds a program (nil
	// is exec.LookPath).
	Custom   func(ctx context.Context, dir string, argv, allow []string, stdin string) (string, error)
	LookPath func(name string) (string, error)
}

func (e *Env) custom(ctx context.Context, dir string, stdin string) (string, error) {
	cfg := e.cfg()
	if e.Custom != nil {
		return e.Custom(ctx, dir, cfg.Command, cfg.Allow, stdin)
	}
	return RunCommand(ctx, dir, cfg.Command, cfg.Allow, stdin)
}

// customProblem says why the custom command cannot run, "" when it can: not
// set, refused (a relative path or a flag, as the Settings box refuses), or
// not found.
func (e *Env) customProblem(cfg Config) string {
	switch {
	case len(cfg.Command) == 0:
		return WhyNoCommand
	case keys.CheckProgram(cfg.Command[0]) != nil:
		return "custom checker command refused: " + keys.CheckProgram(cfg.Command[0]).Error()
	case e.lookPath(cfg.Command[0]) != nil:
		return whyCustomMissing(CommandName(cfg.Command))
	}
	return ""
}

func (e *Env) lookPath(name string) error {
	if e.LookPath != nil {
		_, err := e.LookPath(name)
		return err
	}
	_, err := exec.LookPath(name)
	return err
}

func (e *Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Env) cfg() Config {
	if e.Config != nil {
		return e.Config()
	}
	return Config{Limit: 6, AutoReview: false, Read: true}
}

func (e *Env) codex() Codex {
	if e.Codex != nil {
		return e.Codex()
	}
	return codexcli.New()
}

// Choice is who runs a check: Codex, the custom checker, or Claude for the
// stated reason.
type Choice struct {
	Codex  bool
	Custom bool   // the custom command runs
	Name   string // the custom command's name (its program's)
	Why    string // why no outside checker is used, "" when one is
}

// Outside reports whether an outside checker (Codex or the custom one) runs.
func (c Choice) Outside() bool { return c.Codex || c.Custom }

// Who names the checker of a check that runs: "Codex" or the custom
// command's name.
func (c Choice) Who() string {
	if c.Custom {
		return c.Name
	}
	return "Codex"
}

// The reasons Codex is not used.
const (
	WhyOff     = "Codex checks off"
	WhyMissing = "Codex not installed"
	WhyNear    = "Codex near its plan limit"
	WhyCap     = "Codex cap reached"
	WhyFailed  = "Codex did not run"
	// The custom checker's and the Settings choice's reasons.
	WhyCheckerOff = "outside checker off"
	WhyNoCommand  = "no custom checker command set"
	WhyCustomOff  = "outside checks off"
	WhyCustomCap  = "outside check cap reached"
)

// whyCustomMissing and whyCustomFailed name the custom command.
func whyCustomMissing(name string) string { return name + " not found" }
func whyCustomFailed(name string) string  { return name + " did not run" }

// Choose decides whether a check runs on Codex now, and takes one of today's
// checks when it does. Codex is used when the cap is above 0, the program is
// installed, its own limits do not say the plan is at NearLimit percent of a
// window (a limits read that fails does not stop it), and today's checks are
// not used up.
func (e *Env) Choose(ctx context.Context) Choice {
	cfg := e.cfg()
	limit := cfg.Limit
	switch cfg.Checker {
	case keys.CheckerOff:
		return Choice{Why: WhyCheckerOff}
	case keys.CheckerCustom:
		return e.chooseCustom(cfg)
	}
	if limit <= 0 {
		return Choice{Why: WhyOff}
	}
	c := e.codex()
	if !c.Available() {
		return Choice{Why: WhyMissing}
	}
	if used := e.WS.OutsideUsed(e.now()); used >= limit {
		return Choice{Why: WhyCap} // no need to ask Codex anything
	}
	if lim, err := c.Limits(ctx); err == nil && lim.Near(NearLimit) {
		return Choice{Why: WhyNear}
	}
	ok, _, err := e.WS.TakeOutsideCheck(e.now(), limit)
	if err != nil || !ok {
		return Choice{Why: WhyCap}
	}
	return Choice{Codex: true}
}

// chooseCustom is Choose for the custom command: it is set, found, and
// today's checks are not used up. A custom command has no plan limits Arbor
// can read.
func (e *Env) chooseCustom(cfg Config) Choice {
	if why := e.customProblem(cfg); why != "" {
		return Choice{Why: why}
	}
	name := CommandName(cfg.Command)
	switch {
	case cfg.Limit <= 0:
		return Choice{Why: WhyCustomOff}
	case e.WS.OutsideUsed(e.now()) >= cfg.Limit:
		return Choice{Why: WhyCustomCap}
	}
	if ok, _, err := e.WS.TakeOutsideCheck(e.now(), cfg.Limit); err != nil || !ok {
		return Choice{Why: WhyCustomCap}
	}
	return Choice{Custom: true, Name: name}
}

// Header is the first line of a review comment.
func Header(c Choice) string {
	if c.Custom {
		return "Arbor review (" + c.Name + ")"
	}
	if c.Codex {
		return "Arbor review (Codex)"
	}
	return "Arbor review (Claude, " + c.Why + ")"
}

// Key is the claim key of one pull request head: the repository, the pull
// request's number and the head commit. The key is the one the reviews of a head
// share, so a head is reviewed once.
func Key(repo string, number int, head string) string {
	return fmt.Sprintf("%s#%d@%s", repo, number, head)
}

// codexRole is the role a Codex review runs as: no model or effort of its
// own, so Codex uses its own defaults.
func codexRole() workspace.Role {
	return workspace.Role{Name: "Codex", Kind: workspace.RoleReview, Backend: workspace.BackendCodex}
}

// Skipped says why a review did not run (a notice and a daily-log line).
type Skipped struct{ Why string }

func (s *Skipped) Error() string { return s.Why }

// claim records the head's review before anything runs; a head that was
// claimed before, or an auto review that is off, is Skipped.
func (e *Env) claim(key string) error {
	if !e.cfg().AutoReview {
		return &Skipped{Why: "Codex auto review is off"}
	}
	ok, err := e.WS.ClaimOutsideReview(key, e.now())
	switch {
	case err != nil:
		return &Skipped{Why: "the review record could not be written (" + oneLine(err.Error()) + ")"}
	case !ok:
		return &Skipped{Why: "this head commit was reviewed already"}
	}
	return nil
}

func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

// run picks the reviewer and runs it: Codex when it may be used, and Claude
// when it may not or when the Codex review itself failed. It gives back the
// findings and the choice that produced them. A *Skipped says there is no
// Claude role to fall back on.
func (e *Env) run(ctx context.Context, t review.Target) (string, Choice, error) {
	choice := e.Choose(ctx)
	switch {
	case choice.Codex:
		text, err := e.Once(ctx, t, codexRole())
		if err == nil {
			return text, choice, nil
		}
		if ctx.Err() != nil {
			return "", choice, err
		}
		choice = Choice{Why: WhyFailed}
	case choice.Custom:
		text, err := e.customReview(ctx, t)
		if err == nil {
			return text, choice, nil
		}
		if ctx.Err() != nil {
			return "", choice, err
		}
		choice = Choice{Why: whyCustomFailed(choice.Name)}
	}
	role, ok := e.ClaudeRole()
	if !ok {
		return "", choice, &Skipped{Why: ErrNoClaudeRole.Error() + "; Codex was not used: " + choice.Why}
	}
	text, err := e.Once(ctx, t, role)
	return text, choice, err
}

// Review is one automatic review whose comment the caller posts (the autopilot's
// look at its pull requests): it claims the key, picks Codex or Claude, runs it and gives back
// the whole comment, its first line the header and the head's marker. A
// *Skipped says the review did not run on purpose (off, done before, no
// Claude role).
func (e *Env) Review(ctx context.Context, key, head string, t review.Target) (string, error) {
	if err := e.claim(key); err != nil {
		return "", err
	}
	text, choice, err := e.run(ctx, t)
	if err != nil {
		return "", err
	}
	return review.AutoComment(Header(choice)+" "+review.Marker(head), review.CapFindings(text)), nil
}

// pendingPost is a finished review whose comment could not be posted.
type pendingPost struct {
	dir    string
	number int
	body   string
	marker string
	tries  int
}

// PostFailed says a finished review's comment did not get posted. The review
// is kept: the next look tries the post once more (GaveUp says that was the
// last try). It never means a second review.
type PostFailed struct {
	Err    error
	GaveUp bool
}

func (p *PostFailed) Error() string { return p.Err.Error() }

// ReviewAndPost is Review for a pull request Arbor posts on itself (the
// autopilot's): one review per key, then one comment on pull request number
// in the target's folder, unless a comment with the head's marker is there
// already. A post that fails keeps the findings and is tried once more by the
// next call for the same key; the review is never run again. It returns the
// header that was used.
func (e *Env) ReviewAndPost(ctx context.Context, key, head string, t review.Target, number int) (string, error) {
	marker := review.Marker(head)
	e.mu.Lock()
	p := e.pending[key]
	e.mu.Unlock()
	if p != nil {
		return "", e.post(ctx, key, p)
	}
	if err := e.claim(key); err != nil {
		return "", err
	}
	if done, err := e.Marked(ctx, t.Dir, number, marker); err != nil {
		return "", &Skipped{Why: "the pull request's comments could not be read (" + oneLine(err.Error()) + ")"}
	} else if done {
		return "", &Skipped{Why: "a review of this head is on the pull request already"}
	}
	text, choice, err := e.run(ctx, t)
	if err != nil {
		return "", err
	}
	header := Header(choice)
	p = &pendingPost{dir: t.Dir, number: number, body: review.AutoComment(header+" "+marker, review.CapFindings(text)), marker: marker}
	return header, e.post(ctx, key, p)
}

// post makes one try at posting a finished review. A failure keeps it for one
// more try (the second failure gives up and drops it).
func (e *Env) post(ctx context.Context, key string, p *pendingPost) error {
	p.tries++
	err := e.tryPost(ctx, p)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err == nil {
		delete(e.pending, key)
		return nil
	}
	gaveUp := p.tries >= 2 || ctx.Err() != nil
	if gaveUp {
		delete(e.pending, key)
	} else {
		if e.pending == nil {
			e.pending = map[string]*pendingPost{}
		}
		e.pending[key] = p
	}
	return &PostFailed{Err: err, GaveUp: gaveUp}
}

func (e *Env) tryPost(ctx context.Context, p *pendingPost) error {
	done, err := e.Marked(ctx, p.dir, p.number, p.marker)
	switch {
	case err != nil:
		return err
	case done:
		return nil // it got there after all
	}
	return e.Post(ctx, p.dir, p.number, p.body)
}
