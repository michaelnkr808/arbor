package gitwork

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// IsAncestor reports whether the tip of the arbor/* branch is already part of
// the local branch into (the child's work has landed there). It only reads:
// two rev-parse calls and one merge-base --is-ancestor, nothing is written.
// into follows the rules of DeleteBranch: a plain base branch name, or an
// arbor/* branch only when it is parent, the recorded parent. A branch that
// does not exist is an error, not "false".
func (g *Git) IsAncestor(ctx context.Context, repoDir, branch, into, parent string) (bool, error) {
	if err := checkBranch(branch); err != nil {
		return false, err
	}
	if strings.EqualFold(into, branch) {
		return false, errors.New("a branch cannot be checked as merged into itself")
	}
	if strings.HasPrefix(strings.ToLower(into), "arbor/") {
		if into != parent || checkBranch(parent) != nil {
			return false, fmt.Errorf("%s is an Arbor branch but not this branch's recorded parent", sanitize(into, 60))
		}
	} else if !baseRe.MatchString(into) || strings.Contains(into, "..") {
		return false, fmt.Errorf("%q is not a usable branch name", sanitize(into, 60))
	}
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return false, err
	}
	// Resolve both names to full refs: the target must be a different ref, so
	// an alias (a symbolic ref, a case variant) of the branch itself is refused.
	ref := func(name string) (string, error) {
		out, err := s.text(ctx, "rev-parse", "--symbolic-full-name", "refs/heads/"+name)
		if err != nil || out == "" {
			return "", fmt.Errorf("%q is not a local branch", sanitize(name, 60))
		}
		return out, nil
	}
	branchRef, err := ref(branch)
	if err != nil {
		return false, err
	}
	intoRef, err := ref(into)
	if err != nil {
		return false, err
	}
	if branchRef == intoRef {
		return false, errors.New("a branch cannot be checked as merged into itself")
	}
	tip, err := s.commitOf(ctx, branchRef)
	if err != nil {
		return false, err
	}
	target, err := s.commitOf(ctx, intoRef)
	if err != nil {
		return false, err
	}
	r, err := s.run(ctx, nil, "merge-base", "--is-ancestor", tip, target)
	if err != nil {
		return false, err
	}
	switch r.code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	}
	return false, gitFailed("merge-base", r)
}
