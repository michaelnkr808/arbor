package review

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/keys"
)

// This file is the git half of the review action (review.go).
//
// The idea in plain words: to review a branch, Arbor needs three facts about
// a folder: which branch it is on, which branch the work should be compared
// with (main or master), and the difference between the two. The questions
// are asked through internal/claudecode, whose git runner is hardened against
// a repository's own (untrusted) config; this file only puts the answers
// together.

// MaxDiffChars is how much of a diff is sent to a model: 200,000 characters.
const MaxDiffChars = 200_000

// DiffTruncatedNote is added where a diff was cut at MaxDiffChars.
const DiffTruncatedNote = "\n\n[diff truncated: the rest of the change is not shown]\n"

// TargetTimeout limits working out the target (a handful of git calls).
const TargetTimeout = 30 * time.Second

// Target is what a review looks at: a folder, the branch it is on and
// the branch to compare with.
type Target struct {
	Dir    string // the repository or worktree folder
	Branch string // the branch checked out there
	Base   string // the ref to compare with, such as "main" or "origin/main"
}

// ResolveTarget works out what to review in a folder: the branch it is
// on and the base to compare with. It refuses, in plain words, a folder that
// is not a repository, one not on a branch, one on the base branch itself, and
// one with no commits beyond the base. It runs in a Cmd, never in Update.
func ResolveTarget(ctx context.Context, dir string) (Target, error) {
	return ResolveTargetBase(ctx, dir, "")
}

// ResolveTargetBase is ResolveTarget with a base Arbor already recorded for
// the folder. A recorded base that git no longer knows is ignored and the
// usual base is looked for instead.
func ResolveTargetBase(ctx context.Context, dir, recorded string) (Target, error) {
	branch, err := claudecode.CurrentBranch(ctx, dir)
	if err != nil {
		return Target{}, err
	}
	base := ""
	if recorded != "" {
		if _, err := GitOutput(ctx, dir, "rev-parse", "--verify", "--quiet", recorded+"^{commit}"); err == nil {
			base = recorded
		}
	}
	if base == "" {
		if base, err = claudecode.DefaultBase(ctx, dir); err != nil {
			return Target{}, err
		}
	}
	t := Target{Dir: dir, Branch: branch, Base: base}
	if branch == strings.TrimPrefix(base, "origin/") {
		return t, fmt.Errorf("it is on %s itself, so there is nothing to compare; check out a branch first", branch)
	}
	if n, err := claudecode.CommitsAhead(ctx, dir, base); err == nil && n == 0 {
		return t, fmt.Errorf("%s has no commits beyond %s yet", branch, base)
	}
	return t, nil
}

// gitHardening is placed before every git subcommand the automatic review
// asks: the repository's own config is untrusted, so the program it could name
// for file-change monitoring and its hooks are switched off, and git does not
// write to the index while only reading.
var gitHardening = []string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath="}

// GitOutput runs one read-only git question in dir with the same hardening
// and a clean environment (no GIT_* variables, no AI keys), and returns what
// it printed (at most 1 MiB).
func GitOutput(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, TargetTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append(append([]string{}, gitHardening...), args...)...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	cmd.Env = keys.Environ(func(name string) bool { return strings.HasPrefix(strings.ToUpper(name), "GIT_") })
	var out bytes.Buffer
	cmd.Stdout = &limitWriter{w: &out, left: 1 << 20}
	if err := cmd.Run(); err != nil {
		return nil, errors.New("git could not answer in that folder")
	}
	return out.Bytes(), nil
}

// limitWriter accepts every write but keeps only the first left bytes.
type limitWriter struct {
	w    *bytes.Buffer
	left int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if n := min(len(p), l.left); n > 0 {
		l.w.Write(p[:n])
		l.left -= n
	}
	return len(p), nil
}

// Head is the commit HEAD points at in dir.
func Head(ctx context.Context, dir string) (string, error) {
	out, err := GitOutput(ctx, dir, "rev-parse", "--verify", "HEAD")
	sha := strings.TrimSpace(string(out))
	if err != nil || sha == "" {
		return "", errors.New("could not read the branch's head commit")
	}
	return sha, nil
}

// Worktree is one checked-out folder of a repository.
type Worktree struct {
	Dir    string
	Branch string // "" for a detached HEAD
	Head   string
}

// ParseWorktrees reads the output of git worktree list --porcelain.
func ParseWorktrees(out []byte) []Worktree {
	var all []Worktree
	var cur *Worktree
	for _, line := range strings.Split(string(out), "\n") {
		key, val, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch key {
		case "worktree":
			all = append(all, Worktree{Dir: val})
			cur = &all[len(all)-1]
		case "HEAD":
			if cur != nil {
				cur.Head = val
			}
		case "branch":
			if cur != nil {
				cur.Branch = strings.TrimPrefix(val, "refs/heads/")
			}
		}
	}
	return all
}

// BuildDiff is the committed difference between the base and HEAD (see
// claudecode.Diff for what is switched off). The text is cut at MaxDiffChars
// characters; truncated says so, and the cut is marked in the text itself.
func BuildDiff(ctx context.Context, t Target) (diff string, truncated bool, err error) {
	// MaxDiffChars characters take at most 4 bytes each; a little more is read
	// so a diff of exactly the limit is not called truncated.
	text, dropped, err := claudecode.Diff(ctx, t.Dir, t.Base, 4*MaxDiffChars+4)
	if err != nil {
		return "", false, err
	}
	runes := []rune(strings.ToValidUTF8(text, "�"))
	switch {
	case len(runes) > MaxDiffChars:
		return string(runes[:MaxDiffChars]) + DiffTruncatedNote, true, nil
	case dropped:
		return string(runes) + DiffTruncatedNote, true, nil
	}
	return string(runes), false, nil
}
