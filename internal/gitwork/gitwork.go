// Package gitwork is Arbor's git layer for agent worktrees.
// The idea in plain words: when an agent branches, Arbor gives the child its
// own copy of the code (a git worktree on a branch named arbor/<slug>), and
// later folds it back. Every step here is a small, careful
// git operation that can only touch what Arbor owns: branches named
// arbor/* and worktree folders under Arbor's home. The one exception is a
// merge target, which may be the user's own branch or checkout.
//
// Every git call is hardened the same way as internal/repo and
// internal/claudecode: fsmonitor off, hooks path empty, the repository's
// filter programs blanked, a timeout, and an environment with every GIT_*
// variable and every AI key variable removed (keys.Environ). Repositories
// that define custom merge drivers (programs git would run during a merge)
// are refused for merge operations. Git's own error text is shortened and
// stripped of control characters before it is shown.
//
// Nothing here ever rewrites history, forces a push, or runs git worktree
// remove with --force.
package gitwork

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// Timeouts. Variables so tests can lower them.
var (
	gitTimeout  = 30 * time.Second
	pushTimeout = 120 * time.Second
)

const maxOutput = 8 << 20 // bytes of git output kept for any one call

// Sentinel errors callers can test with errors.Is.
var (
	ErrNotArborBranch = errors.New("not an arbor/* branch; Arbor only touches branches it created")
	ErrOutsideHome    = errors.New("that folder is not an Arbor worktree folder under Arbor's home")
	ErrDirty          = errors.New("the merge target has uncommitted changes")
	ErrConflict       = errors.New("the merge would conflict; nothing was changed")
	ErrNoGH           = errors.New("the gh command is not installed")
	ErrSecretFile     = errors.New("an untracked file looks like a secret")
)

// Git runs Arbor's git operations. Home is Arbor's home folder; worktrees
// live in <Home>/worktrees/<project-id>/<slug>.
type Git struct {
	home string // cleaned, symlinks resolved when it exists
	// beforeMerge is a test seam: when set, MergeInto calls it right before
	// its last check of the target. Always nil in the real program.
	beforeMerge func()
}

// New returns a Git for the given Arbor home (an absolute path).
func New(home string) (*Git, error) {
	if !filepath.IsAbs(home) {
		return nil, errors.New("Arbor's home must be an absolute path")
	}
	return &Git{home: realPath(home)}, nil
}

// Home returns Arbor's home folder.
func (g *Git) Home() string { return g.home }

var (
	branchRe = regexp.MustCompile(`^arbor/[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	slugRe   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	projRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	remoteRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	baseRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
)

// checkBranch refuses anything not named arbor/<slug>.
func checkBranch(branch string) error {
	if !branchRe.MatchString(branch) {
		return fmt.Errorf("%w: %q", ErrNotArborBranch, sanitize(branch, 60))
	}
	return nil
}

// BranchName returns the branch for a slug.
func BranchName(slug string) string { return "arbor/" + slug }

// WorktreePath returns <home>/worktrees/<project-id>/<slug>, or an error if a
// part is not a safe single path segment.
func (g *Git) WorktreePath(projectID, slug string) (string, error) {
	if !projRe.MatchString(projectID) {
		return "", fmt.Errorf("unsafe project id %q", sanitize(projectID, 40))
	}
	if !slugRe.MatchString(slug) {
		return "", fmt.Errorf("unsafe slug %q", sanitize(slug, 40))
	}
	return filepath.Join(g.home, "worktrees", projectID, slug), nil
}

// checkWorktree refuses a path that is not exactly
// <home>/worktrees/<project-id>/<slug> after resolving symlinks, so a link
// inside the home cannot lead outside it. It returns the cleaned,
// symlink-resolved path that was checked; git must run in exactly that path,
// never in the raw one the caller gave (a raw "link/../x" means something
// different to the kernel than to a lexical clean).
//
// The one other folder it takes is a worktree an agent program made for a
// branch of Arbor's (checkMade).
func (g *Git) checkWorktree(ctx context.Context, p string) (string, error) {
	own, err := g.checkOwn(p)
	if !errors.Is(err, ErrOutsideHome) {
		return own, err
	}
	m, madeErr := checkMade(ctx, p, "", "")
	switch {
	case madeErr == nil:
		return m.path, nil
	case errors.Is(madeErr, ErrMadeGone):
		return "", madeErr
	}
	return "", err
}

func (g *Git) checkOwn(p string) (string, error) {
	if !filepath.IsAbs(p) {
		return "", ErrOutsideHome
	}
	root := realPath(filepath.Join(g.home, "worktrees"))
	if root != filepath.Join(g.home, "worktrees") {
		return "", ErrOutsideHome // the worktrees folder is itself a link leading elsewhere
	}
	real := realPath(p)
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrOutsideHome
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 2 || !projRe.MatchString(parts[0]) || !slugRe.MatchString(parts[1]) {
		return "", ErrOutsideHome
	}
	return real, nil
}

// realPath resolves symlinks in the longest existing prefix of p and appends
// the rest, so it works for paths that do not exist yet.
func realPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; cur = filepath.Dir(cur) {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(r, rest)
		}
		if filepath.Dir(cur) == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
	}
}

// sanitize removes control characters and cuts s to max characters.
func sanitize(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if unicode.IsControl(r) {
			r = ' '
		}
		if n >= max {
			b.WriteString("...")
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

// ---- running git ----

// session runs git in one folder with that repository's filter programs
// blanked.
type session struct {
	g     *Git
	dir   string
	extra []string
	limit time.Duration
}

var hardening = []string{
	"--no-optional-locks",
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=",
	"-c", "protocol.ext.allow=never",
	"-c", "commit.gpgsign=false",
	"-c", "core.pager=cat",
}

// open starts a session in dir (which must exist) and blanks every filter
// program named in the repository's configuration.
func (g *Git) open(ctx context.Context, dir string) (*session, error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("the folder must be an absolute path")
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, errors.New("the folder does not exist")
	}
	s := &session{g: g, dir: dir}
	r, err := s.run(ctx, nil, "config", "--name-only", "-z", "--get-regexp", `^filter\.`)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	if r.code == 0 {
		for _, key := range strings.Split(string(r.out), "\x00") {
			rest, ok := strings.CutPrefix(key, "filter.")
			i := strings.LastIndex(rest, ".")
			if !ok || i <= 0 {
				continue
			}
			name := rest[:i]
			if seen[name] {
				continue
			}
			if strings.ContainsAny(name, "=\n") {
				return nil, errors.New("the repository defines a filter with an unusual name; refusing")
			}
			seen[name] = true
			for _, k := range []string{"clean", "smudge", "process"} {
				s.extra = append(s.extra, "-c", "filter."+name+"."+k+"=")
			}
			s.extra = append(s.extra, "-c", "filter."+name+".required=false")
		}
	}
	return s, nil
}

type result struct {
	out       []byte
	errText   string
	code      int
	truncated bool
}

// capBuf keeps the first max bytes and notes that the rest was dropped.
type capBuf struct {
	max       int
	buf       bytes.Buffer
	truncated bool
}

func (c *capBuf) Write(p []byte) (int, error) {
	room := c.max - c.buf.Len()
	if room < len(p) {
		c.truncated = true
		if room > 0 {
			c.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return c.buf.Write(p)
}

// run executes git with the hardening options. A non-zero exit is returned in
// result.code, not as an error; err is only for failing to run git at all
// (not installed, timed out, cancelled). env adds variables (such as
// GIT_INDEX_FILE) to the cleaned environment.
func (s *session) run(ctx context.Context, env []string, args ...string) (*result, error) {
	return s.runLimit(ctx, gitTimeout, maxOutput, env, args...)
}

func (s *session) runLimit(ctx context.Context, timeout time.Duration, limit int, env []string, args ...string) (*result, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	all := append(append([]string{}, hardening...), s.extra...)
	for _, kv := range env {
		if strings.HasPrefix(kv, "GIT_INDEX_FILE=") {
			// A split index would make git write a shared-index file into
			// .git even though the index it works on is our temporary copy.
			all = append(all, "-c", "core.splitIndex=false")
		}
	}
	cmd := exec.CommandContext(ctx, "git", append(all, args...)...)
	cmd.Dir = s.dir
	cmd.WaitDelay = time.Second
	cmd.Env = append(gitEnv(), env...)
	stdout := &capBuf{max: limit}
	stderr := &capBuf{max: 4096}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := cmd.Run()
	res := &result{out: stdout.buf.Bytes(), errText: stderr.buf.String(), truncated: stdout.truncated}
	if err == nil {
		return res, nil
	}
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, errors.New("git took too long")
	case ctx.Err() != nil:
		return nil, errors.New("the request was cancelled")
	case errors.Is(err, exec.ErrNotFound):
		return nil, errors.New("git is not installed")
	case errors.As(err, &ee):
		res.code = ee.ExitCode()
		return res, nil
	default:
		return nil, errors.New("git could not be run")
	}
}

// must runs git and turns a non-zero exit into an error that carries a short,
// cleaned first line of git's message.
func (s *session) must(ctx context.Context, env []string, args ...string) ([]byte, error) {
	r, err := s.run(ctx, env, args...)
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		return nil, gitFailed(subcommand(args), r)
	}
	return r.out, nil
}

// subcommand returns the first argument that is not an option, for messages.
func subcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		if !strings.HasPrefix(args[i], "-") {
			return args[i]
		}
	}
	return "command"
}

func gitFailed(sub string, r *result) error {
	line, _, _ := strings.Cut(strings.TrimSpace(r.errText), "\n")
	line = sanitize(line, 200)
	if line == "" {
		return fmt.Errorf("git %s failed (exit %d)", sub, r.code)
	}
	return fmt.Errorf("git %s failed: %s", sub, line)
}

// gitEnv is the caller's environment minus every GIT_* variable and every AI
// key variable, plus a switch that stops git asking for a password.
func gitEnv() []string {
	env := keys.Environ(func(name string) bool {
		return strings.HasPrefix(strings.ToUpper(name), "GIT_")
	})
	return append(env, "GIT_TERMINAL_PROMPT=0")
}

func (s *session) text(ctx context.Context, args ...string) (string, error) {
	out, err := s.must(ctx, nil, args...)
	return strings.TrimSpace(string(out)), err
}

// currentBranch returns the branch checked out in the folder ("" if detached).
func (s *session) currentBranch(ctx context.Context) (string, error) {
	r, err := s.run(ctx, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return "", err
	}
	if r.code != 0 {
		return "", nil
	}
	return strings.TrimSpace(string(r.out)), nil
}

// requireArborBranch checks that the folder has an arbor/* branch checked out
// and returns its name.
func (s *session) requireArborBranch(ctx context.Context) (string, error) {
	b, err := s.currentBranch(ctx)
	if err != nil {
		return "", err
	}
	if err := checkBranch(b); err != nil {
		return "", err
	}
	return b, nil
}

// commitOf resolves a branch, tag or commit id to a commit id. A name that
// starts with "-" is refused so it cannot be read as an option.
func (s *session) commitOf(ctx context.Context, ref string) (string, error) {
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, "\x00\n") {
		return "", fmt.Errorf("%q is not a usable commit or branch", sanitize(ref, 60))
	}
	r, err := s.run(ctx, nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	if r.code != 0 {
		return "", fmt.Errorf("%q was not found", sanitize(ref, 60))
	}
	return strings.TrimSpace(string(r.out)), nil
}

func (s *session) branchExists(ctx context.Context, branch string) (bool, error) {
	r, err := s.run(ctx, nil, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		return false, err
	}
	return r.code == 0, nil
}

// identity gives commits a name when the user has none configured, so a
// commit never fails for that reason.
func (s *session) identity(ctx context.Context) []string {
	var out []string
	if r, err := s.run(ctx, nil, "config", "user.name"); err != nil || r.code != 0 || strings.TrimSpace(string(r.out)) == "" {
		out = append(out, "-c", "user.name=Arbor")
	}
	if r, err := s.run(ctx, nil, "config", "user.email"); err != nil || r.code != 0 || strings.TrimSpace(string(r.out)) == "" {
		out = append(out, "-c", "user.email=arbor@localhost")
	}
	return out
}

// refuseMergeDrivers stops a merge in a repository whose configuration names
// a custom merge driver, because git would run that program.
func (s *session) refuseMergeDrivers(ctx context.Context) error {
	r, err := s.run(ctx, nil, "config", "--name-only", "--get-regexp", `^merge\..*\.driver$`)
	if err != nil {
		return err
	}
	if r.code == 0 && strings.TrimSpace(string(r.out)) != "" {
		return errors.New("the repository defines a custom merge driver; Arbor will not run it")
	}
	return nil
}
