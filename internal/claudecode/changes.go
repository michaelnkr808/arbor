package claudecode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
)

// ChangeStatus says how a file differs from the last commit.
type ChangeStatus string

// The ways a file can differ.
const (
	ChangeAdded     ChangeStatus = "added"
	ChangeModified  ChangeStatus = "modified"
	ChangeDeleted   ChangeStatus = "deleted"
	ChangeUntracked ChangeStatus = "untracked"
)

// Change is one file that differs in a session's worktree.
type Change struct {
	Path   string       // relative to the worktree, slash-separated, cleaned for display
	Status ChangeStatus // one of the Change constants
}

// maxChanges caps the list so a huge worktree cannot flood the screen.
const maxChanges = 500

// gitHardening are options placed before every git subcommand. A repository's
// own .git/config is untrusted, and git can run programs named in config.
// core.fsmonitor runs a program to learn which files changed, so it is forced
// off; core.hooksPath is emptied; --no-optional-locks keeps git from writing
// to the index while we only read. Filter programs (filter.<name>.clean and
// friends) are switched off per name by filterOverrides, and the diff call also
// passes --no-ext-diff and --no-textconv, which stop configured diff programs
// from running.
var gitHardening = []string{
	"--no-optional-locks",
	"-c", "core.fsmonitor=false",
	"-c", "core.hooksPath=",
}

// gitTimeout is how long any single git call may run before it is killed.
// It is a variable only so tests can lower it.
var gitTimeout = 10 * time.Second

// baseCandidates are tried in order when nothing better is known.
var baseCandidates = []string{"origin/HEAD", "origin/main", "origin/master", "main", "master"}

// gitRepo runs hardened git commands in one folder. extra holds the "-c"
// options that switch off the repository's filter programs.
type gitRepo struct {
	dir   string
	extra []string
}

// Changes lists the files that differ in a session's worktree: everything
// changed since the worktree branched off its base (committed or not), plus
// new files git does not track yet. If base is empty the start point is the
// oldest reflog entry of the worktree's own branch (worktree-<name>), which
// is where the session began even if that was not main; failing that, the
// first of origin/HEAD, origin/main, origin/master, main and master that
// exists; failing that, only changes since the last commit are shown.
// Submodules are deliberately not inspected (--ignore-submodules): looking
// inside one would run git against that submodule's own, separate config.
func Changes(ctx context.Context, worktree, base string) ([]Change, error) {
	if !filepath.IsAbs(worktree) {
		return nil, errors.New("the worktree folder must be an absolute path")
	}
	if info, err := os.Stat(worktree); err != nil || !info.IsDir() {
		return nil, errors.New("the worktree folder does not exist")
	}
	g := &gitRepo{dir: worktree}
	if err := g.disableFilters(ctx); err != nil {
		return nil, err
	}
	since, err := g.diffStart(ctx, base)
	if err != nil {
		return nil, err
	}
	tracked, err := g.run(ctx, "diff", "--name-status", "-z", "--no-renames",
		"--no-ext-diff", "--no-textconv", "--ignore-submodules", since, "--")
	if err != nil {
		return nil, err
	}
	untracked, err := g.run(ctx, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	changes := append(parseNameStatus(tracked), parseUntracked(untracked)...)
	if len(changes) > maxChanges {
		changes = changes[:maxChanges]
	}
	return changes, nil
}

// disableFilters finds every filter name in the repository's config and adds
// options that blank its clean, smudge and process programs. git runs the
// clean program when it compares a working file with the index, so without
// this a config file could make "git diff" run any program.
func (g *gitRepo) disableFilters(ctx context.Context) error {
	// --get-regexp exits 1 when nothing matches, which is not a failure here.
	out, err := g.run(ctx, "config", "--name-only", "-z", "--get-regexp", `^filter\.`)
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		return nil
	}
	seen := map[string]bool{}
	for _, key := range strings.Split(string(out), "\x00") {
		name, ok := filterName(key)
		if !ok || seen[name] {
			continue
		}
		if strings.ContainsAny(name, "=\n") {
			// "-c key=value" would split in the wrong place, so refuse.
			return errors.New("the repository defines a filter with an unusual name; not reading it")
		}
		seen[name] = true
		for _, setting := range []string{"clean", "smudge", "process"} {
			g.extra = append(g.extra, "-c", "filter."+name+"."+setting+"=")
		}
		g.extra = append(g.extra, "-c", "filter."+name+".required=false")
	}
	return nil
}

// filterName extracts <name> from a config key "filter.<name>.<setting>".
// The name may itself contain dots, so it runs to the last dot.
func filterName(key string) (string, bool) {
	rest, ok := strings.CutPrefix(key, "filter.")
	if !ok {
		return "", false
	}
	i := strings.LastIndex(rest, ".")
	if i <= 0 {
		return "", false
	}
	return rest[:i], true
}

// diffStart picks the commit to compare against.
func (g *gitRepo) diffStart(ctx context.Context, base string) (string, error) {
	if base != "" {
		return g.mergeBaseWith(ctx, []string{base}, true)
	}
	if sha := g.branchStart(ctx); sha != "" {
		return sha, nil
	}
	return g.mergeBaseWith(ctx, baseCandidates, false)
}

// branchStart returns the commit the current branch was created at: the oldest
// reflog entry of a worktree-<name> branch, if it is still an ancestor of HEAD.
// It returns "" when the answer is not clear.
func (g *gitRepo) branchStart(ctx context.Context) string {
	out, err := g.run(ctx, "symbolic-ref", "--quiet", "HEAD")
	ref := strings.TrimSpace(string(out))
	if err != nil || !strings.HasPrefix(ref, "refs/heads/worktree-") {
		return ""
	}
	log, err := g.run(ctx, "reflog", "show", "--format=%H", ref, "--")
	if err != nil {
		return ""
	}
	lines := strings.Fields(string(log)) // newest first
	if len(lines) == 0 {
		return ""
	}
	oldest := lines[len(lines)-1]
	if _, err := g.run(ctx, "merge-base", "--is-ancestor", oldest, "HEAD"); err != nil {
		return ""
	}
	return oldest
}

// mergeBaseWith returns the merge base of HEAD and the first ref that exists.
// With required set, a missing ref is an error; otherwise HEAD is the fallback.
func (g *gitRepo) mergeBaseWith(ctx context.Context, refs []string, required bool) (string, error) {
	for _, ref := range refs {
		if strings.HasPrefix(ref, "-") {
			return "", fmt.Errorf("base %q is not allowed", ref)
		}
		if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
			continue // this ref does not exist, try the next one
		}
		out, err := g.run(ctx, "merge-base", "HEAD", ref)
		if err != nil {
			continue
		}
		return strings.TrimSpace(string(out)), nil
	}
	if required {
		return "", fmt.Errorf("base %q was not found in the worktree", refs[0])
	}
	return "HEAD", nil
}

// parseNameStatus reads "git diff --name-status -z" output: status, NUL, path, NUL, ...
func parseNameStatus(out []byte) []Change {
	fields := strings.Split(string(out), "\x00")
	var changes []Change
	for i := 0; i+1 < len(fields); i += 2 {
		changes = append(changes, Change{Path: displayPath(fields[i+1]), Status: statusWord(fields[i])})
	}
	return changes
}

// statusWord names git's one-letter status.
func statusWord(letter string) ChangeStatus {
	switch letter {
	case "A":
		return ChangeAdded
	case "D":
		return ChangeDeleted
	default:
		return ChangeModified
	}
}

// parseUntracked reads "git ls-files -z" output: paths separated by NUL.
func parseUntracked(out []byte) []Change {
	var changes []Change
	for _, path := range strings.Split(string(out), "\x00") {
		if path != "" {
			changes = append(changes, Change{Path: displayPath(path), Status: ChangeUntracked})
		}
	}
	return changes
}

// displayPath removes control characters from a file name before it is shown.
func displayPath(p string) string { return cleanLine(p) }

// run runs a hardened git command in the folder and returns its output (at
// most maxOutput bytes, the end of it). Every GIT_* environment variable is
// removed, so nothing from the caller's environment (GIT_DIR,
// GIT_CONFIG_COUNT, GIT_EXTERNAL_DIFF, ...) can change what git does.
// exec.CommandContext kills git when the deadline passes, and WaitDelay stops
// us waiting on output pipes something else still holds.
func (g *gitRepo) run(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()

	all := append(append([]string{}, gitHardening...), g.extra...)
	cmd := exec.CommandContext(ctx, "git", append(all, args...)...)
	cmd.Dir = g.dir
	cmd.WaitDelay = time.Second
	cmd.Env = gitEnv()
	stdout := &tailBuffer{max: maxOutput}
	cmd.Stdout = stdout
	if err := cmd.Run(); err != nil {
		return nil, gitError(ctx, err)
	}
	if stdout.dropped {
		// A cut-off list would start in the middle of an entry; refuse instead.
		return nil, errors.New("the worktree has too many changes to list")
	}
	return stdout.data, nil
}

// gitEnv is the environment for git: the caller's, minus every GIT_*
// variable and every AI key variable. It is non-nil, so exec does not fall
// back to inheriting everything.
func gitEnv() []string {
	return keys.Environ(func(name string) bool {
		return strings.HasPrefix(strings.ToUpper(name), "GIT_")
	})
}

// gitError gives a short fixed reason; git's own text is never repeated.
func gitError(ctx context.Context, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return errors.New("git took too long")
	case ctx.Err() != nil:
		return errors.New("the request was cancelled")
	case errors.Is(err, exec.ErrNotFound):
		return errors.New("git is not installed")
	default:
		return errors.New("git could not read the worktree")
	}
}
