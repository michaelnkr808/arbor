package gitwork

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// largeUntracked is the size of untracked, non-ignored files above which a
// snapshot or commit returns a warning.
const largeUntracked = 50 << 20

// The secret patterns below are a copy of the ones internal/repo uses to hide
// secret-looking files from the model (deniedFilePatterns and the private
// folders in deniedDirs; that package does not export them). Keep the two in
// step. node_modules is left out on purpose: it is huge, not secret, and the
// size warning covers it.
var secretDirs = map[string]bool{
	".ssh": true, ".aws": true, ".gnupg": true, ".kube": true, ".docker": true,
}

var secretFilePatterns = []string{
	".env*", "*.env",
	"*.pem", "*.crt", "*.cer", "*.p8", "*.key", "*.p12", "*.pfx", "*.ppk", "*.keystore", "*.jks", "*.kdbx",
	"id_rsa*", "id_ed25519*", "id_ecdsa*", "id_dsa*",
	".netrc", ".npmrc", ".pypirc", ".htpasswd", ".git-credentials", ".pgpass",
	"client_secret*.json", "application_default_credentials.json", "service-account*.json",
	"*.asc", ".dev.vars",
	"credentials", "credentials.*",
	"secrets", "secrets.*", "secret", "secret.*",
	"*.tfvars", "*.tfstate",
}

// looksSecret reports whether a slash-separated relative path has a part that
// looks like a secret.
func looksSecret(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		lower := strings.ToLower(part)
		if secretDirs[lower] {
			return true
		}
		for _, pat := range secretFilePatterns {
			if ok, _ := path.Match(pat, lower); ok {
				return true
			}
		}
	}
	return false
}

// untrackedCheck lists the untracked, non-ignored files in the folder, refuses
// if any looks like a secret, and returns a warning if they are very large.
// This is what a snapshot or commit-all would sweep in with "git add -A".
func (s *session) untrackedCheck(ctx context.Context) (warnings []string, err error) {
	secrets, total, err := s.untrackedScan(ctx)
	if err != nil {
		return nil, err
	}
	if len(secrets) > 0 {
		shown := secrets
		if len(shown) > 5 {
			shown = shown[:5]
		}
		return nil, fmt.Errorf("%w: %s (add it to .gitignore or move it away first)", ErrSecretFile, strings.Join(shown, ", "))
	}
	if total > largeUntracked {
		warnings = append(warnings, fmt.Sprintf("the new, untracked files add up to about %d MB", total>>20))
	}
	return warnings, nil
}

// untrackedScan lists the untracked, non-ignored files of the folder: the
// secret-looking ones, and the total size of the regular files that are not.
func (s *session) untrackedScan(ctx context.Context) (secrets []string, total int64, err error) {
	out, err := s.must(ctx, nil, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, 0, err
	}
	for _, rel := range strings.Split(string(out), "\x00") {
		if rel == "" {
			continue
		}
		if looksSecret(rel) {
			secrets = append(secrets, sanitize(rel, 80))
			continue
		}
		if info, err := os.Lstat(filepath.Join(s.dir, filepath.FromSlash(rel))); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	return secrets, total, nil
}

// LargeUntracked is the size of new, unignored files above which a snapshot
// warns (and the branch question asks a second Enter).
const LargeUntracked = largeUntracked

// UntrackedSize is how many bytes of new, unignored files a snapshot of the
// folder would carry, for the warning that must come before anything is
// written. It only reads: git runs with Arbor's hardening (fsmonitor off, hooks
// blanked, the repository's filter programs blanked, a cleaned environment),
// and nothing is written to the repository. dir is an Arbor worktree or the
// top of a normal work tree, as for Snapshot and SnapshotRepo. Secret-looking
// files are not counted (the snapshot itself refuses them).
func (g *Git) UntrackedSize(ctx context.Context, dir string) (int64, error) {
	if !filepath.IsAbs(dir) {
		return 0, ErrOutsideHome
	}
	real := realPath(dir)
	if checked, err := g.checkWorktree(ctx, dir); err == nil {
		real = checked
	}
	s, err := g.open(ctx, real)
	if err != nil {
		return 0, err
	}
	_, total, err := s.untrackedScan(ctx)
	return total, err
}

// SnapshotResult is what Snapshot returns.
type SnapshotResult struct {
	Commit   string    // the snapshot commit (HEAD itself when the folder is clean)
	Clean    bool      // nothing to capture: Commit is HEAD
	Warnings []string  // for the caller to show, for example a large untracked part
	At       time.Time // when the code was captured (an agent still writing can change it a moment later)
}

// Snapshot captures the current code of a worktree as a commit object without
// touching the worktree: its files, its index, its stash list and HEAD stay
// exactly as they were. It copies the index to a temporary file under Arbor's
// home (never writing .git/index), adds everything to the copy (new files
// included, .gitignore respected), writes a tree, and commits it on top of
// HEAD with the message "arbor: snapshot of <parent> at branch time".
//
// It refuses if an untracked, non-ignored file looks like a secret (so it can
// never end up on a branch that may be pushed). Callers branch the child from
// the returned commit.
func (g *Git) Snapshot(ctx context.Context, worktree, parentName string) (*SnapshotResult, error) {
	worktree, err := g.checkWorktree(ctx, worktree)
	if err != nil {
		return nil, err
	}
	s, err := g.open(ctx, worktree)
	if err != nil {
		return nil, err
	}
	return s.snapshot(ctx, parentName)
}

// SnapshotRepo is Snapshot for an agent that works in the project's own
// folder (the top of a normal work tree), which is not an Arbor worktree. It
// reads the user's checkout and writes only git objects: the temporary index
// is a copy of the user's, so their index, files, stash and HEAD stay as they
// were. It refuses a folder that is not the top of a real work tree, a bare
// repository, and any folder that lies inside <home>/worktrees (those go
// through Snapshot).
func (g *Git) SnapshotRepo(ctx context.Context, repoDir, parentName string) (*SnapshotResult, error) {
	if !filepath.IsAbs(repoDir) {
		return nil, ErrOutsideHome
	}
	real := realPath(repoDir)
	root := realPath(filepath.Join(g.home, "worktrees"))
	if rel, err := filepath.Rel(root, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("%w: use the worktree snapshot for an Arbor worktree", ErrOutsideHome)
	}
	s, err := g.open(ctx, real)
	if err != nil {
		return nil, err
	}
	if bare, err := s.text(ctx, "rev-parse", "--is-bare-repository"); err != nil || bare != "false" {
		return nil, errors.New("that folder is not a normal work tree (it is bare or not a repository)")
	}
	top, err := s.text(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, errors.New("that folder is not a git work tree")
	}
	if realPath(top) != real {
		return nil, errors.New("that folder is not the top of a git work tree")
	}
	return s.snapshot(ctx, parentName)
}

// snapshot is the shared body of Snapshot and SnapshotRepo.
func (s *session) snapshot(ctx context.Context, parentName string) (*SnapshotResult, error) {
	at := time.Now()
	head, err := s.commitOf(ctx, "HEAD")
	if err != nil {
		return nil, err
	}
	warnings, err := s.untrackedCheck(ctx)
	if err != nil {
		return nil, err
	}
	tree, cleanup, err := s.treeWithEverything(ctx)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	headTree, err := s.text(ctx, "rev-parse", "HEAD^{tree}")
	if err != nil {
		return nil, err
	}
	if tree == headTree {
		return &SnapshotResult{Commit: head, Clean: true, Warnings: warnings, At: at}, nil
	}
	msg := "arbor: snapshot of " + sanitize(parentName, 100) + " at branch time"
	args := append(s.identity(ctx), "commit-tree", tree, "-p", head, "-m", msg)
	commit, err := s.text(ctx, args...)
	if err != nil {
		return nil, err
	}
	return &SnapshotResult{Commit: commit, Warnings: warnings, At: at}, nil
}

// treeWithEverything returns the id of a tree holding the worktree as it is
// now, built in a temporary copy of the index. The caller must call cleanup.
func (s *session) treeWithEverything(ctx context.Context) (tree string, cleanup func(), err error) {
	idx, cleanup, err := s.tempIndex(ctx)
	if err != nil {
		return "", nil, err
	}
	env := []string{"GIT_INDEX_FILE=" + idx}
	if _, err := s.must(ctx, env, "add", "-A"); err != nil {
		cleanup()
		return "", nil, err
	}
	tree, err = func() (string, error) {
		out, err := s.must(ctx, env, "write-tree")
		return strings.TrimSpace(string(out)), err
	}()
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return tree, cleanup, nil
}

// tempIndex copies the folder's index to a new file under Arbor's home and
// returns its path. A missing index gives an empty temporary one.
func (s *session) tempIndex(ctx context.Context) (string, func(), error) {
	rel, err := s.text(ctx, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", nil, err
	}
	src := rel
	if !filepath.IsAbs(src) {
		src = filepath.Join(s.dir, src)
	}
	tmpRoot := filepath.Join(s.g.home, "tmp")
	if err := os.MkdirAll(tmpRoot, 0o700); err != nil {
		return "", nil, fmt.Errorf("could not create Arbor's temp folder: %w", err)
	}
	dir, err := os.MkdirTemp(tmpRoot, "index-")
	if err != nil {
		return "", nil, fmt.Errorf("could not create a temporary index: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	dst := filepath.Join(dir, "index")
	data, err := os.ReadFile(src)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		cleanup()
		return "", nil, fmt.Errorf("could not read the index: %w", err)
	}
	if err == nil {
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			cleanup()
			return "", nil, fmt.Errorf("could not copy the index: %w", err)
		}
		// Keep the original's mtime: git treats an entry as possibly stale (and
		// compares contents) when it is not older than the index file, so a
		// same-size edit made in the same second must not look clean.
		if info, err := os.Stat(src); err == nil {
			_ = os.Chtimes(dst, info.ModTime(), info.ModTime())
		}
	}
	return dst, cleanup, nil
}
