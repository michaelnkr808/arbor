package gitwork

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Limits for what the diff pane gets.
const (
	DefaultDiffBytes = 256 << 10
	maxStatFiles     = 500
)

// FileStat is one changed file in a diff stat.
type FileStat struct {
	Path    string
	Added   int
	Deleted int
	Binary  bool // counts are not available
}

// DiffResult is a capped diff.
type DiffResult struct {
	Text      string
	Truncated bool // the diff was longer than the cap
}

// diffArgs are the options that keep a diff free of external programs.
var diffArgs = []string{"--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "--ignore-submodules"}

// withNewFiles runs fn with GIT_INDEX_FILE pointing at a throwaway copy of the
// index in which untracked files are registered as "intent to add", so a diff
// against a commit shows new files too. The real index is never touched.
func (s *session) withNewFiles(ctx context.Context, fn func(env []string) error) error {
	idx, cleanup, err := s.tempIndex(ctx)
	if err != nil {
		return err
	}
	defer cleanup()
	objects, err := s.text(ctx, "rev-parse", "--git-path", "objects")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(objects) {
		objects = filepath.Join(s.dir, objects)
	}
	if strings.ContainsAny(objects, "\"\\\n\r") {
		return errors.New("the repository's path has characters git cannot take in an object path list")
	}
	if strings.Contains(objects, string(filepath.ListSeparator)) {
		objects = "\"" + objects + "\""
	}
	scratch := filepath.Join(filepath.Dir(idx), "objects")
	if err := os.MkdirAll(scratch, 0o700); err != nil {
		return fmt.Errorf("could not create a temporary object folder: %w", err)
	}
	env := []string{
		"GIT_INDEX_FILE=" + idx,
		"GIT_OBJECT_DIRECTORY=" + scratch,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + objects,
	}
	if _, err := s.must(ctx, env, "add", "-A", "-N"); err != nil {
		return err
	}
	return fn(env)
}

// Diff returns the diff of a worktree (uncommitted and untracked changes
// included) against base, a commit or branch such as the fork point. Output is
// cut at maxBytes (DefaultDiffBytes when 0) and Truncated says so. No
// external diff or textconv program runs, and control characters other than
// newline and tab are removed from the text so file contents cannot drive the
// terminal.
func (g *Git) Diff(ctx context.Context, worktree, base string, maxBytes int) (*DiffResult, error) {
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return nil, err
	}
	return s.diffAgainst(ctx, base, maxBytes)
}

// diffAgainst is the body of Diff on an opened folder.
func (s *session) diffAgainst(ctx context.Context, base string, maxBytes int) (*DiffResult, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultDiffBytes
	}
	sha, err := s.commitOf(ctx, base)
	if err != nil {
		return nil, err
	}
	res := &DiffResult{}
	err = s.withNewFiles(ctx, func(env []string) error {
		args := append(append([]string{"diff"}, diffArgs...), sha, "--")
		r, err := s.runLimit(ctx, gitTimeout, maxBytes, env, args...)
		if err != nil {
			return err
		}
		if r.code != 0 {
			return gitFailed("diff", r)
		}
		res.Text = cleanDiff(string(r.out))
		res.Truncated = r.truncated
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// MergeBase returns the commit where the worktree's HEAD and base (a branch or
// commit) last had the same history: what a diff against base should start from
// to show only what the worktree would add. It changes nothing.
func (g *Git) MergeBase(ctx context.Context, worktree, base string) (string, error) {
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return "", err
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return "", err
	}
	sha, err := s.commitOf(ctx, base)
	if err != nil {
		return "", err
	}
	head, err := s.commitOf(ctx, "HEAD")
	if err != nil {
		return "", err
	}
	r, err := s.run(ctx, nil, "merge-base", sha, head)
	if err != nil {
		return "", err
	}
	if r.code != 0 {
		return "", fmt.Errorf("%q and this branch have no common history", sanitize(base, 60))
	}
	return strings.TrimSpace(string(r.out)), nil
}

// DiffStat lists the changed files against base with added and deleted line
// counts, capped at 500 files (more reports truncated).
func (g *Git) DiffStat(ctx context.Context, worktree, base string) (stats []FileStat, truncated bool, err error) {
	worktree, err = g.checkWorktree(ctx, worktree)
	if err != nil {
		return nil, false, err
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return nil, false, err
	}
	return s.diffStatAgainst(ctx, base)
}

// diffStatAgainst is the body of DiffStat on an opened folder.
func (s *session) diffStatAgainst(ctx context.Context, base string) (stats []FileStat, truncated bool, err error) {
	sha, err := s.commitOf(ctx, base)
	if err != nil {
		return nil, false, err
	}
	err = s.withNewFiles(ctx, func(env []string) error {
		args := append(append([]string{"diff", "--numstat", "-z"}, diffArgs...), sha, "--")
		r, err := s.run(ctx, env, args...)
		if err != nil {
			return err
		}
		if r.code != 0 {
			return gitFailed("diff", r)
		}
		if r.truncated {
			truncated = true
		}
		for _, rec := range strings.Split(string(r.out), "\x00") {
			if rec == "" {
				continue
			}
			parts := strings.SplitN(rec, "\t", 3)
			if len(parts) != 3 {
				continue
			}
			if len(stats) >= maxStatFiles {
				truncated = true
				break
			}
			fs := FileStat{Path: sanitize(parts[2], 300)}
			if parts[0] == "-" || parts[1] == "-" {
				fs.Binary = true
			} else {
				fs.Added, _ = strconv.Atoi(parts[0])
				fs.Deleted, _ = strconv.Atoi(parts[1])
			}
			stats = append(stats, fs)
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return stats, truncated, nil
}

// cleanDiff drops control characters except newline and tab.
func cleanDiff(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return -1
		}
		return r
	}, s)
}
