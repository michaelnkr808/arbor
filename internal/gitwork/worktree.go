package gitwork

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Slugify turns a task title into a slug: lowercase letters, digits and
// single hyphens, at most 40 characters, never empty.
func Slugify(title string) string {
	var b strings.Builder
	dash := true
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	if s == "" {
		return "agent"
	}
	return s
}

// UniqueSlug returns a slug for want that no existing arbor/<slug> branch in
// repoDir uses and whose worktree folder does not exist, adding -2, -3, ...
// when needed. A slug is never reused while its branch exists.
func (g *Git) UniqueSlug(ctx context.Context, repoDir, projectID, want string) (string, error) {
	return g.uniqueSlug(ctx, repoDir, projectID, want, nil)
}

func (g *Git) uniqueSlug(ctx context.Context, repoDir, projectID, want string, taken func(slug string) (bool, error)) (string, error) {
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return "", err
	}
	base := Slugify(want)
	for i := 1; i < 1000; i++ {
		slug := base
		if i > 1 {
			suffix := fmt.Sprintf("-%d", i)
			if len(slug)+len(suffix) > 40 {
				slug = strings.Trim(slug[:40-len(suffix)], "-")
			}
			slug += suffix
		}
		p, err := g.WorktreePath(projectID, slug)
		if err != nil {
			return "", err
		}
		exists, err := s.branchExists(ctx, BranchName(slug))
		if err != nil {
			return "", err
		}
		if _, statErr := os.Lstat(p); exists || !errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if taken != nil {
			if used, err := taken(slug); err != nil {
				return "", err
			} else if used {
				continue
			}
		}
		return slug, nil
	}
	return "", errors.New("could not find a free name for this branch")
}

// CreateWorktree makes the worktree <home>/worktrees/<projectID>/<slug> and the
// new branch arbor/<slug>, starting from commit, in the repository at
// repoDir. It refuses if the branch or the folder already exists.
func (g *Git) CreateWorktree(ctx context.Context, repoDir, projectID, slug, commit string) (worktree, branch string, err error) {
	worktree, err = g.WorktreePath(projectID, slug)
	if err != nil {
		return "", "", err
	}
	branch = BranchName(slug)
	if err := checkBranch(branch); err != nil {
		return "", "", err
	}
	worktree, err = g.checkWorktree(ctx, worktree)
	if err != nil {
		return "", "", err
	}
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return "", "", err
	}
	sha, err := s.commitOf(ctx, commit)
	if err != nil {
		return "", "", err
	}
	if exists, err := s.branchExists(ctx, branch); err != nil {
		return "", "", err
	} else if exists {
		return "", "", fmt.Errorf("the branch %s already exists", branch)
	}
	if _, err := os.Lstat(worktree); err == nil {
		return "", "", errors.New("the worktree folder already exists")
	}
	if err := os.MkdirAll(filepath.Dir(worktree), 0o700); err != nil {
		return "", "", fmt.Errorf("could not create the worktrees folder: %w", err)
	}
	if _, err := s.must(ctx, nil, "worktree", "add", "-q", "-b", branch, worktree, sha); err != nil {
		return "", "", err
	}
	return worktree, branch, nil
}

// AddWorktree puts an existing arbor/* branch back at worktree (for resuming
// a paused agent). The folder must not exist yet.
func (g *Git) AddWorktree(ctx context.Context, repoDir, worktree, branch string) error {
	if err := checkBranch(branch); err != nil {
		return err
	}
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return err
	}
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return err
	}
	if exists, err := s.branchExists(ctx, branch); err != nil {
		return err
	} else if !exists {
		return fmt.Errorf("the branch %s does not exist", branch)
	}
	if _, err := os.Lstat(worktree); err == nil {
		return errors.New("the worktree folder already exists")
	}
	if err := os.MkdirAll(filepath.Dir(worktree), 0o700); err != nil {
		return fmt.Errorf("could not create the worktrees folder: %w", err)
	}
	_, err = s.must(ctx, nil, "worktree", "add", "-q", worktree, branch)
	return err
}

// RemoveReason says why a worktree is being removed. Removal is allowed only
// after a successful fold or an explicit discard, never as a side effect of
// pausing.
type RemoveReason int

const (
	RemoveAfterFold RemoveReason = iota + 1 // the branch was merged into its parent
	RemoveDiscard                           // the user chose to throw the work away
)

// IgnoredReport lists ignored files present in a worktree. Removing the
// worktree deletes them silently (node_modules, .env, build output), so show
// this before asking for confirmation.
type IgnoredReport struct {
	Entries []string // top-level ignored files and folders (a folder ends in /), capped
	Total   int      // how many entries there are in all
}

const maxIgnoredShown = 200

// IgnoredFiles reports the ignored files in an Arbor worktree.
func (g *Git) IgnoredFiles(ctx context.Context, worktree string) (*IgnoredReport, error) {
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return nil, err
	}
	out, err := s.must(ctx, nil, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	if err != nil {
		return nil, err
	}
	rep := &IgnoredReport{}
	for _, e := range strings.Split(string(out), "\x00") {
		if e == "" {
			continue
		}
		rep.Total++
		if len(rep.Entries) < maxIgnoredShown {
			rep.Entries = append(rep.Entries, sanitize(e, 120))
		}
	}
	return rep, nil
}

// RemoveWorktree removes an Arbor worktree folder with a plain "git worktree
// remove" (never --force), so git refuses if the folder holds uncommitted or
// untracked files; commit first. Ignored files are deleted with the folder
// (see IgnoredFiles). The branch is kept. repoDir is the project's own
// repository, which git needs because it cannot remove the folder it runs in.
// A worktree an agent program made is removed by that program (removeMade).
func (g *Git) RemoveWorktree(ctx context.Context, repoDir, worktree string, why RemoveReason) error {
	switch why {
	case RemoveAfterFold, RemoveDiscard:
	default:
		return errors.New("a worktree is removed only after a fold or an explicit discard")
	}
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return err
	}
	w, err := g.open(ctx, worktree)
	if err != nil {
		return err
	}
	if _, err := w.requireArborBranch(ctx); err != nil {
		return err
	}
	if made, err := checkMade(ctx, worktree, "", repoDir); err == nil {
		return g.removeMade(ctx, repoDir, made)
	} else if InMadeRoot(worktree) {
		return err
	}
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return err
	}
	_, err = s.must(ctx, nil, "worktree", "remove", worktree)
	return err
}

// DeleteBranch deletes an arbor/* branch that is already merged into the local
// branch into. into may be an arbor/* branch only when it is parent, the
// recorded parent, and never the branch itself. It refuses an unmerged
// branch, and git refuses one that is checked out in a worktree.
func (g *Git) DeleteBranch(ctx context.Context, repoDir, branch, into, parent string) error {
	if err := checkBranch(branch); err != nil {
		return err
	}
	// Names are compared case-insensitively, so ARBOR/X cannot name x's own
	// branch (or a look-alike parent) on a case-insensitive disk.
	if strings.EqualFold(into, branch) {
		return errors.New("a branch cannot be checked as merged into itself")
	}
	if strings.HasPrefix(strings.ToLower(into), "arbor/") && (into != parent || checkBranch(parent) != nil) {
		return fmt.Errorf("%s is an Arbor branch but not this branch's recorded parent; not deleting", sanitize(into, 60))
	}
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return err
	}
	tip, err := s.commitOf(ctx, "refs/heads/"+branch)
	if err != nil {
		return err
	}
	// Resolve both names to full refs: the target must be a different ref.
	ref := func(name string) (string, error) {
		out, err := s.text(ctx, "rev-parse", "--symbolic-full-name", "refs/heads/"+name)
		if err != nil || out == "" {
			return "", fmt.Errorf("%q is not a local branch", sanitize(name, 60))
		}
		return out, nil
	}
	branchRef, err := ref(branch)
	if err != nil {
		return err
	}
	intoRef, err := ref(into)
	if err != nil {
		return err
	}
	if branchRef == intoRef {
		return errors.New("a branch cannot be checked as merged into itself")
	}
	target, err := s.commitOf(ctx, intoRef)
	if err != nil {
		return err
	}
	r, err := s.run(ctx, nil, "merge-base", "--is-ancestor", tip, target)
	if err != nil {
		return err
	}
	if r.code != 0 {
		return fmt.Errorf("the branch %s is not merged into %s; not deleting it", branch, sanitize(into, 60))
	}
	// -D is safe here: we just proved the branch is merged; plain -d would
	// judge "merged" against the repository's current HEAD instead.
	_, err = s.must(ctx, nil, "branch", "-D", branch)
	return err
}

// DeleteUnstartedBranch deletes the arbor/* branch that CreateWorktree just
// made, when whatever should have used it never started. It refuses unless the
// branch still points exactly at tip (the commit it was created from), so a
// branch that has any work of its own on it, or any other branch, is never
// deleted. The worktree must already be removed (git refuses otherwise).
func (g *Git) DeleteUnstartedBranch(ctx context.Context, repoDir, branch, tip string) error {
	if err := checkBranch(branch); err != nil {
		return err
	}
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return err
	}
	want, err := s.commitOf(ctx, tip)
	if err != nil {
		return err
	}
	have, err := s.commitOf(ctx, "refs/heads/"+branch)
	if err != nil {
		return err
	}
	if have != want {
		return fmt.Errorf("the branch %s has moved on from where it was made; not deleting it", branch)
	}
	_, err = s.must(ctx, nil, "branch", "-D", branch)
	return err
}

// CommitResult is what CommitAll returns.
type CommitResult struct {
	Commit   string // the new commit, or HEAD when there was nothing to commit
	Changed  bool   // false when the worktree had no changes
	Warnings []string
}

// CommitAll commits every change in an Arbor worktree (new files included,
// .gitignore respected) on its arbor/* branch. It refuses if an untracked file
// looks like a secret. With nothing to commit it succeeds and says so.
func (g *Git) CommitAll(ctx context.Context, worktree, message string) (*CommitResult, error) {
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(message) == "" {
		return nil, errors.New("the commit message is empty")
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return nil, err
	}
	if _, err := s.requireArborBranch(ctx); err != nil {
		return nil, err
	}
	warnings, err := s.untrackedCheck(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.must(ctx, nil, "add", "-A"); err != nil {
		return nil, err
	}
	r, err := s.run(ctx, nil, "diff", "--cached", "--quiet", "--ignore-submodules", "--no-ext-diff")
	if err != nil {
		return nil, err
	}
	if r.code == 0 {
		head, err := s.commitOf(ctx, "HEAD")
		return &CommitResult{Commit: head, Warnings: warnings}, err
	}
	if r.code != 1 {
		return nil, gitFailed("diff", r)
	}
	args := append(s.identity(ctx), "commit", "-q", "--no-verify", "-m", message)
	if _, err := s.must(ctx, nil, args...); err != nil {
		return nil, err
	}
	head, err := s.commitOf(ctx, "HEAD")
	return &CommitResult{Commit: head, Changed: true, Warnings: warnings}, err
}
