package claudecode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// This file exports the few hardened git questions the review action asks
// (internal/app/review.go). They share the runner and the hardening of
// Changes, so there is one place that knows how to run git on a repository
// whose config is not trusted.

// headBuffer is a Writer that keeps the first max bytes and quietly discards
// the rest. It accepts every write, so git is never stopped by a full pipe.
type headBuffer struct {
	data    []byte
	max     int
	dropped bool
}

// Write keeps what fits.
func (b *headBuffer) Write(p []byte) (int, error) {
	room := b.max - len(b.data)
	switch {
	case room >= len(p):
		b.data = append(b.data, p...)
	case room > 0:
		b.data = append(b.data, p[:room]...)
		b.dropped = true
	default:
		b.dropped = true
	}
	return len(p), nil
}

// runHead is run for output that may be big: it keeps the first limit bytes
// and reports whether more was dropped, instead of refusing.
func (g *gitRepo) runHead(ctx context.Context, limit int, args ...string) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	all := append(append([]string{}, gitHardening...), g.extra...)
	cmd := exec.CommandContext(ctx, "git", append(all, args...)...)
	cmd.Dir = g.dir
	cmd.WaitDelay = time.Second
	cmd.Env = gitEnv()
	out := &headBuffer{max: limit}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return nil, false, gitError(ctx, err)
	}
	return out.data, out.dropped, nil
}

// checkDir fails unless dir is an existing folder.
func checkDir(dir string) error {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return errors.New("the folder does not exist")
	}
	return nil
}

// Diff is "git diff <base>...HEAD" in dir: the committed changes since the
// branch left base. External diff and textconv programs are off, the
// repository's filter programs are blanked and submodules are not inspected.
// At most limit bytes are returned; truncated says more was dropped (the cut
// may fall inside a character, so a caller that shows the text cuts again).
func Diff(ctx context.Context, dir, base string, limit int) (text string, truncated bool, err error) {
	if strings.HasPrefix(base, "-") {
		return "", false, fmt.Errorf("base %q is not allowed", base)
	}
	if err := checkDir(dir); err != nil {
		return "", false, err
	}
	g := &gitRepo{dir: dir}
	if err := g.disableFilters(ctx); err != nil {
		return "", false, err
	}
	out, dropped, err := g.runHead(ctx, limit, "diff", "--no-color", "--no-ext-diff", "--no-textconv",
		"--ignore-submodules", base+"...HEAD", "--")
	if err != nil {
		return "", false, err
	}
	return string(out), dropped, nil
}

// DefaultBase is the branch work in dir is normally compared with: the first
// of origin/HEAD, origin/main, origin/master, main and master that exists.
// origin/HEAD is returned as the branch it points at (such as origin/main)
// when that can be read. It is an error when none exists.
func DefaultBase(ctx context.Context, dir string) (string, error) {
	if err := checkDir(dir); err != nil {
		return "", err
	}
	g := &gitRepo{dir: dir}
	for _, ref := range baseCandidates {
		if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
			continue
		}
		if ref == "origin/HEAD" {
			if out, err := g.run(ctx, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
				if target := strings.TrimSpace(string(out)); target != "" {
					return target, nil
				}
			}
		}
		return ref, nil
	}
	return "", errors.New("no main or master branch was found to compare with")
}

// CurrentBranch is the branch checked out in dir. It is an error for a
// detached HEAD or a folder that is not a repository.
func CurrentBranch(ctx context.Context, dir string) (string, error) {
	if err := checkDir(dir); err != nil {
		return "", err
	}
	out, err := (&gitRepo{dir: dir}).run(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	branch := strings.TrimSpace(string(out))
	if err != nil || branch == "" {
		return "", errors.New("that folder is not on a branch (or is not a git repository)")
	}
	return branch, nil
}

// CommitsAhead counts the commits in dir's HEAD that base does not have.
func CommitsAhead(ctx context.Context, dir, base string) (int, error) {
	if strings.HasPrefix(base, "-") {
		return 0, fmt.Errorf("base %q is not allowed", base)
	}
	out, err := (&gitRepo{dir: dir}).run(ctx, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		return 0, err
	}
	var n int
	if _, err := fmt.Sscan(strings.TrimSpace(string(out)), &n); err != nil {
		return 0, errors.New("git printed something unexpected")
	}
	return n, nil
}
