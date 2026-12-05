package gitwork

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Extra sentinel errors for merges.
var (
	ErrBranchMoved     = errors.New("the branch has moved since the fold was shown; nothing was merged")
	ErrIgnoredInTheWay = errors.New("the merge would overwrite ignored files in the target")
	ErrTargetMoved     = errors.New("the branch you are merging into changed (another branch was checked out, or it moved on) while Arbor was checking it; nothing was merged")
)

// DryMergeResult is the outcome of a trial merge.
type DryMergeResult struct {
	Clean     bool
	Conflicts []string // conflicted file names when not clean
	Tree      string   // the merged tree id when Clean
}

// DryMerge asks git what merging source into target would do, without
// changing anything (git merge-tree --write-tree writes only loose objects,
// no ref, index or file changes). source must be an arbor/* branch; target is
// any branch or commit in the repository at repoDir (the parent's
// branch or the base branch). Exit 0 is clean, 1 is a conflict; anything else
// is an error.
func (g *Git) DryMerge(ctx context.Context, repoDir, target, source string) (*DryMergeResult, error) {
	if err := checkBranch(source); err != nil {
		return nil, err
	}
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return nil, err
	}
	src, err := s.commitOf(ctx, "refs/heads/"+source)
	if err != nil {
		return nil, err
	}
	return s.dryMerge(ctx, target, src)
}

func (s *session) dryMerge(ctx context.Context, target, srcCommit string) (*DryMergeResult, error) {
	if err := s.refuseMergeDrivers(ctx); err != nil {
		return nil, err
	}
	t, err := s.commitOf(ctx, target)
	if err != nil {
		return nil, err
	}
	r, err := s.run(ctx, nil, "merge-tree", "--write-tree", "--name-only", "--no-messages", t, srcCommit)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(string(r.out), "\n"), "\n")
	switch r.code {
	case 0:
		return &DryMergeResult{Clean: true, Tree: strings.TrimSpace(lines[0])}, nil
	case 1:
		res := &DryMergeResult{}
		for _, l := range lines[1:] { // line 1 is the tree id
			if l != "" {
				res.Conflicts = append(res.Conflicts, sanitize(l, 300))
			}
		}
		return res, nil
	default:
		return nil, gitFailed("merge-tree", r)
	}
}

// MergeInto merges one exact commit of the arbor/* branch source into the
// branch checked out in targetDir with --no-ff and the given message.
// targetBranch is the branch the user was shown as the target: when targetDir
// is on any other branch (at the start, or again just before the merge) it
// refuses with ErrTargetMoved.
// expected is the commit of source that was shown to the user; the merge uses
// that commit id and refuses (ErrBranchMoved) if the branch has moved on.
// targetDir is the parent's worktree or, for a top-level agent, the user's own
// checkout, so it is the one folder allowed outside Arbor's
// home. It refuses when the target has any uncommitted or untracked file
// (ErrDirty), when HEAD is not on a branch, when a dry merge shows conflicts
// (ErrConflict), and when an ignored file in the target sits at a path the
// merge would bring in (ErrIgnoredInTheWay, naming the files); in those cases
// nothing is changed. If the merge itself fails it is aborted.
func (g *Git) MergeInto(ctx context.Context, targetDir, targetBranch, source, expected, message string) (string, error) {
	if err := checkBranch(source); err != nil {
		return "", err
	}
	if strings.TrimSpace(message) == "" {
		return "", errors.New("the merge message is empty")
	}
	s, err := g.open(ctx, targetDir)
	if err != nil {
		return "", err
	}
	if err := s.refuseMergeDrivers(ctx); err != nil {
		return "", err
	}
	want, err := s.commitOf(ctx, expected)
	if err != nil {
		return "", err
	}
	tip, err := s.commitOf(ctx, "refs/heads/"+source)
	if err != nil {
		return "", err
	}
	if tip != want {
		return "", ErrBranchMoved
	}
	branch, err := s.currentBranch(ctx)
	if err != nil {
		return "", err
	}
	if branch == "" {
		return "", errors.New("the merge target is not on a branch")
	}
	// The branch the user was shown. If the folder is on another branch by now,
	// the checks below would only vouch for the wrong one.
	if branch != targetBranch {
		return "", ErrTargetMoved
	}
	st, err := s.must(ctx, nil, "status", "--porcelain", "--untracked-files=all", "--ignore-submodules")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(st)) != "" {
		return "", ErrDirty
	}
	// Remember where the target stood during the checks, so a branch switch or
	// a new commit in the meantime is noticed before anything is merged.
	targetHead, err := s.commitOf(ctx, "HEAD")
	if err != nil {
		return "", err
	}
	dry, err := s.dryMerge(ctx, targetHead, want)
	if err != nil {
		return "", err
	}
	if !dry.Clean {
		return "", ErrConflict
	}
	hits, err := s.ignoredInTheWay(ctx, dry.Tree)
	if err != nil {
		return "", err
	}
	if len(hits) > 0 {
		shown := hits
		if len(shown) > 5 {
			shown = shown[:5]
		}
		for i := range shown {
			shown[i] = sanitize(shown[i], 80)
		}
		return "", fmt.Errorf("%w: %s (move them away first)", ErrIgnoredInTheWay, strings.Join(shown, ", "))
	}
	if g.beforeMerge != nil {
		g.beforeMerge() // test seam: lets a test change the target at this exact moment
	}
	if err := s.checkTargetStill(ctx, branch, targetHead); err != nil {
		return "", err
	}
	// Merge the commit id, not the branch name, so it is exactly what was shown.
	args := append(s.identity(ctx), "merge", "--no-ff", "--no-verify", "--no-stat", "-q", "-m", message, want)
	r, err := s.run(ctx, nil, args...)
	if err != nil {
		return "", err
	}
	if r.code != 0 {
		_, _ = s.run(ctx, nil, "merge", "--abort")
		return "", gitFailed("merge", r)
	}
	return s.text(ctx, "rev-parse", "HEAD")
}

// checkTargetStill is the last look before the merge: the target is still on
// the same branch and at the same commit as when the checks ran (ErrTargetMoved
// when not).
func (s *session) checkTargetStill(ctx context.Context, branch, head string) error {
	nowBranch, err := s.currentBranch(ctx)
	if err != nil {
		return err
	}
	nowHead, err := s.commitOf(ctx, "HEAD")
	if err != nil {
		return err
	}
	if nowBranch != branch || nowHead != head {
		return ErrTargetMoved
	}
	return nil
}
