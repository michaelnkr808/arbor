package gitwork

import (
	"context"
	"errors"
	"path/filepath"
)

// This file is the read-only side of an agent Arbor did not start: such
// an agent works in the user's own folder, the project's, one of its linked
// worktrees, or a subfolder of either, never in an Arbor worktree. Nothing here
// writes to the repository; the temporary index the diff uses lives under
// Arbor's home.

// openRepoDir opens a folder inside a normal git work tree.
func (g *Git) openRepoDir(ctx context.Context, dir string) (*session, error) {
	if !filepath.IsAbs(dir) {
		return nil, ErrOutsideHome
	}
	s, err := g.open(ctx, realPath(dir))
	if err != nil {
		return nil, err
	}
	if bare, err := s.text(ctx, "rev-parse", "--is-bare-repository"); err != nil || bare != "false" {
		return nil, errors.New("that folder is not a normal work tree (it is bare or not a repository)")
	}
	return s, nil
}

// RepoRoot is the top of the git work tree dir is in. For a linked worktree it
// is that worktree's own top, not the main repository's. The fork of an agent
// that works in a subfolder snapshots this folder.
func (g *Git) RepoRoot(ctx context.Context, dir string) (string, error) {
	s, err := g.openRepoDir(ctx, dir)
	if err != nil {
		return "", err
	}
	top, err := s.text(ctx, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return "", errors.New("that folder is not a git work tree")
	}
	return realPath(top), nil
}

// DiffRepo is Diff against HEAD for such a folder: what the agent working there
// has changed and not committed, new files included. Same hardening and caps as
// Diff.
func (g *Git) DiffRepo(ctx context.Context, dir string, maxBytes int) (*DiffResult, error) {
	s, err := g.openRepoDir(ctx, dir)
	if err != nil {
		return nil, err
	}
	return s.diffAgainst(ctx, "HEAD", maxBytes)
}

// DiffStatRepo is DiffStat against HEAD for such a folder.
func (g *Git) DiffStatRepo(ctx context.Context, dir string) ([]FileStat, bool, error) {
	s, err := g.openRepoDir(ctx, dir)
	if err != nil {
		return nil, false, err
	}
	return s.diffStatAgainst(ctx, "HEAD")
}
