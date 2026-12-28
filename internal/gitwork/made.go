package gitwork

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/programs"
)

var removeTimeout = 2 * time.Minute

var ErrNotMade = errors.New("that folder is not a worktree an agent program made for a branch of Arbor's")

var ErrMadeGone = errors.New("only the program that makes such a worktree can put it back, and what was committed is on its arbor/ branch")

type madeWorktree struct {
	path, head, branch string
	maker              programs.Kind
}

func (m madeWorktree) slug() string { return filepath.Base(m.path) }

type notMadeError struct{ why string }

func (e notMadeError) Error() string { return ErrNotMade.Error() + ": " + e.why }

func (notMadeError) Unwrap() error { return ErrNotMade }

func notMade(format string, args ...any) error { return notMadeError{fmt.Sprintf(format, args...)} }

func WhyNotMade(err error) string {
	var e notMadeError
	if errors.As(err, &e) {
		return e.why
	}
	return err.Error()
}

type otherBranch struct{ on, want string }

func (e otherBranch) Error() string {
	if e.on == "" {
		return "the worktree is on no branch now, not on " + e.want
	}
	return "the worktree is on the branch " + sanitize(e.on, 40) + ", not on " + e.want
}

func (otherBranch) Unwrap() error { return ErrNotMade }

func madePlace(path string) (madeWorktree, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.ContainsAny(path, "\r\n") {
		return madeWorktree{}, notMade("its path is not a clean absolute path")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return madeWorktree{}, notMade("the home folder is not known")
	}
	for _, k := range programs.CopyMakers() {
		root := k.CopyRoot(home)
		real := realPath(root)
		for _, r := range []string{root, real} {
			rel, ok := strings.CutPrefix(path, r+string(filepath.Separator))
			if !ok {
				continue
			}
			parts := strings.Split(rel, string(filepath.Separator))
			at := filepath.Join(real, rel)
			switch {
			case len(parts) != 2 || !slugRe.MatchString(parts[1]):
				return madeWorktree{}, notMade("it is not directly in a repository's folder of %s's worktrees", k.Name)
			case realPath(path) != at:
				return madeWorktree{}, notMade("a link on its path leads elsewhere")
			}
			if _, err := os.Lstat(at); errors.Is(err, os.ErrNotExist) {
				return madeWorktree{}, fmt.Errorf("%s made the worktree %s and it is gone; %w", k.Name, sanitize(path, 200), ErrMadeGone)
			}
			return madeWorktree{path: at, maker: k}, nil
		}
	}
	return madeWorktree{}, notMade("it is in no agent program's worktrees folder")
}

func (s *session) gitDirs(ctx context.Context) (own, common string, err error) {
	out, err := s.text(ctx, "rev-parse", "--absolute-git-dir", "--git-common-dir")
	if err != nil {
		return "", "", err
	}
	own, common, ok := strings.Cut(out, "\n")
	if !ok {
		return "", "", errors.New("git did not say where the repository is")
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(s.dir, common)
	}
	return realPath(own), realPath(common), nil
}

func (s *session) worktrees(ctx context.Context) ([]madeWorktree, error) {
	out, err := s.text(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var all []madeWorktree
	for line := range strings.Lines(out) {
		key, value, _ := strings.Cut(strings.TrimRight(line, "\n"), " ")
		switch {
		case key == "worktree":
			all = append(all, madeWorktree{path: value})
		case len(all) == 0:
		case key == "HEAD":
			all[len(all)-1].head = value
		case key == "branch":
			all[len(all)-1].branch = strings.TrimPrefix(value, "refs/heads/")
		}
	}
	return all, nil
}

func lookMade(ctx context.Context, path, repoDir string) (madeWorktree, error) {
	m, err := madePlace(path)
	if err != nil {
		return m, err
	}
	g := &Git{}
	s, err := g.open(ctx, m.path)
	if err != nil {
		return m, err
	}
	top, err := s.text(ctx, "rev-parse", "--show-toplevel")
	if err != nil || realPath(top) != m.path {
		return m, notMade("it is not the top of a git worktree")
	}
	own, common, err := s.gitDirs(ctx)
	switch {
	case err != nil:
		return m, err
	case own == common:
		return m, notMade("it is a repository of its own, not a linked worktree")
	}
	if repoDir != "" {
		r, err := g.open(ctx, realPath(repoDir))
		if err != nil {
			return m, err
		}
		if _, project, err := r.gitDirs(ctx); err != nil {
			return m, err
		} else if project != common {
			return m, notMade("it is a worktree of another repository")
		}
	}
	all, err := s.worktrees(ctx)
	if err != nil {
		return m, err
	}
	at := slices.IndexFunc(all, func(w madeWorktree) bool { return realPath(w.path) == m.path })
	if at < 1 {
		return m, notMade("git does not list it as a linked worktree")
	}
	m.head, m.branch = all[at].head, all[at].branch
	return m, nil
}

func checkMade(ctx context.Context, path, branch, repoDir string) (madeWorktree, error) {
	m, err := lookMade(ctx, path, repoDir)
	if err != nil {
		return m, err
	}
	want := BranchName(m.slug())
	switch {
	case branch != "" && branch != want:
		return m, notMade("%s is not the branch Arbor made there", sanitize(branch, 60))
	case m.branch != want:
		return m, otherBranch{on: m.branch, want: want}
	}
	return m, nil
}

func CheckMade(ctx context.Context, path, branch, repoDir string) error {
	if repoDir == "" || checkBranch(branch) != nil {
		return notMade("its project or its branch is not known")
	}
	_, err := checkMade(ctx, path, branch, repoDir)
	return err
}

func InMadeRoot(path string) bool {
	_, err := madePlace(path)
	return err == nil || errors.Is(err, ErrMadeGone)
}

func (g *Git) TakeMade(ctx context.Context, repoDir, parentDir, path, slug, commit string) (worktree, branch string, err error) {
	m, err := lookMade(ctx, path, repoDir)
	if err != nil {
		return "", "", err
	}
	branch = BranchName(slug)
	s, err := g.open(ctx, m.path)
	if err != nil {
		return "", "", err
	}
	want, err := s.commitOf(ctx, commit)
	if err != nil {
		return "", "", err
	}
	exists, err := s.branchExists(ctx, branch)
	switch {
	case err != nil:
		return "", "", err
	case m.path == realPath(parentDir):
		return "", "", notMade("it is the folder of the agent it was branched from")
	case m.slug() != slug:
		return "", "", notMade("its name is not the one Arbor asked for")
	case m.head != want:
		return "", "", notMade("it is not at the snapshot's commit")
	case m.branch != "":
		return "", "", notMade("it is on the branch %s already", sanitize(m.branch, 60))
	case exists:
		return "", "", fmt.Errorf("the branch %s already exists", branch)
	}
	if err := checkBranch(branch); err != nil {
		return "", "", err
	}
	if _, err := s.must(ctx, nil, "switch", "-q", "-c", branch); err != nil {
		return "", "", err
	}
	if _, err := checkMade(ctx, m.path, branch, repoDir); err != nil {
		return "", "", err
	}
	return m.path, branch, nil
}

func (g *Git) FindMade(ctx context.Context, repoDir, slug string, k programs.Kind) (string, error) {
	s, err := g.open(ctx, repoDir)
	if err != nil {
		return "", err
	}
	all, err := s.worktrees(ctx)
	if err != nil {
		return "", err
	}
	for _, w := range all {
		if m, err := madePlace(realPath(w.path)); err == nil && m.maker.ID == k.ID && m.slug() == slug {
			return m.path, nil
		}
	}
	return "", nil
}

func madeNamed(k programs.Kind, slug string) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	root := k.CopyRoot(home)
	repos, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s's worktrees folder can't be read: %w", k.Name, err)
	}
	var found []string
	for _, r := range repos {
		at := filepath.Join(root, r.Name(), slug)
		if _, err := os.Lstat(at); err == nil {
			found = append(found, at)
		}
	}
	return found, nil
}

func (g *Git) UniqueMadeSlug(ctx context.Context, repoDir, projectID, want string, k programs.Kind) (string, error) {
	return g.uniqueSlug(ctx, repoDir, projectID, want, func(slug string) (bool, error) {
		found, err := madeNamed(k, slug)
		return len(found) > 0, err
	})
}

func (g *Git) removeMade(ctx context.Context, repoDir string, m madeWorktree) error {
	if _, err := checkMade(ctx, m.path, m.branch, repoDir); err != nil {
		return err
	}
	s, err := g.open(ctx, m.path)
	if err != nil {
		return err
	}
	left, err := s.text(ctx, "status", "--porcelain", "--untracked-files=normal")
	switch {
	case err != nil:
		return err
	case left != "":
		return errors.New("it holds uncommitted or untracked files")
	}
	same, err := madeNamed(m.maker, m.slug())
	switch {
	case err != nil:
		return err
	case len(same) != 1:
		return fmt.Errorf("%s has %d worktrees named %s, and it removes them by name", m.maker.Name, len(same), m.slug())
	}
	bin, err := exec.LookPath(m.maker.Program)
	if err != nil {
		return fmt.Errorf("%s made it and has to remove it, and %s was not found", m.maker.Name, m.maker.Program)
	}
	ctx, cancel := context.WithTimeout(ctx, removeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, m.maker.RemoveWords(m.slug())...)
	cmd.Dir, cmd.WaitDelay = realPath(repoDir), time.Second
	strip := m.maker.Launch().StripEnv
	cmd.Env = keys.Environ(func(name string) bool {
		return strings.HasPrefix(strings.ToUpper(name), "GIT_") || slices.Contains(strip, name)
	})
	if home, err := os.UserHomeDir(); err == nil && m.maker.SettingsFolderSet(home) != "" {
		cmd.Env = append(cmd.Env, m.maker.Launch().ConfigDirEnv+"="+m.maker.SettingsFolderSet(home))
	}
	out := &capBuf{max: 4096}
	cmd.Stdout, cmd.Stderr = out, out
	err = cmd.Run()
	said := sanitize(strings.TrimSpace(out.buf.String()), 300)
	if _, gone := os.Lstat(m.path); errors.Is(gone, os.ErrNotExist) {
		return nil
	}
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%s did not finish removing it in time", m.maker.Name)
	case said != "":
		return fmt.Errorf("%s kept it: %s", m.maker.Name, said)
	case err != nil:
		return fmt.Errorf("%s kept it (%w)", m.maker.Name, err)
	}
	return fmt.Errorf("%s said it removed it, and it is still there", m.maker.Name)
}
