package gitwork

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// TurnStore holds the turn records of one repository: a bare repository at
// <home>/turns/<repo-id>.git that never has an alternates file. A capture
// reaches the source repository's objects only through the environment, so
// the store's gc can never touch the source, and every turn record carries all
// of its blobs, so the source's gc can never break a record.
type TurnStore struct {
	g      *Git
	dir    string
	format string
}

var (
	turnRefRe  = regexp.MustCompile(`^refs/turns/[0-9a-f]{64}/[0-9]+$`)
	objectIDRe = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
)

var ErrTurnSnapshotMissing = errors.New("the turn's snapshot is missing")

// OpenTurnStore opens <home>/turns/<repoID>.git, creating it (bare, with the
// object format of the repository workTree belongs to) when it does not exist.
// It refuses a store with an alternates file or another object format.
func (g *Git) OpenTurnStore(ctx context.Context, repoID, workTree string) (*TurnStore, error) {
	if !projRe.MatchString(repoID) {
		return nil, fmt.Errorf("unsafe repository id %q", sanitize(repoID, 40))
	}
	if !filepath.IsAbs(workTree) {
		return nil, errors.New("the folder must be an absolute path")
	}
	src, err := g.open(ctx, realPath(workTree))
	if err != nil {
		return nil, err
	}
	format, err := src.turnText(ctx, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return nil, ErrTurnsNotGit
	}
	root := filepath.Join(g.home, "turns")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("could not create the turns folder: %w", err)
	}
	dir := filepath.Join(root, repoID+".git")
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		if err := g.initTurnStore(ctx, root, dir, format); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	t := &TurnStore{g: g, dir: dir}
	if err := t.check(ctx, format); err != nil {
		return nil, err
	}
	return t, nil
}

// initTurnStore creates the bare store in a fresh folder and renames it into
// place, so a second opener sees either nothing or a whole store.
func (g *Git) initTurnStore(ctx context.Context, root, dir, format string) error {
	tmp, err := os.MkdirTemp(root, ".new-")
	if err != nil {
		return fmt.Errorf("could not create the turn store: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	s := &session{g: g, dir: root}
	if _, err := s.turnMust(ctx, nil, nil, "init", "--bare", "-q", "--template=", "--object-format="+format, tmp); err != nil {
		return err
	}
	env := []string{"GIT_DIR=" + tmp}
	for _, kv := range [][2]string{{"gc.auto", "0"}, {"core.logAllRefUpdates", "false"}} {
		if _, err := s.turnMust(ctx, env, nil, "config", kv[0], kv[1]); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		if _, statErr := os.Lstat(dir); statErr == nil {
			return nil
		}
		return fmt.Errorf("could not create the turn store: %w", err)
	}
	return nil
}

// check refuses a store that is not a plain bare repository of the expected
// object format, or that has an alternates file.
func (t *TurnStore) check(ctx context.Context, format string) error {
	info, err := os.Lstat(t.dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("the turn store is not a folder")
	}
	if _, err := os.Lstat(filepath.Join(t.dir, "objects", "info", "alternates")); err == nil {
		return errors.New("the turn store has an alternates file; refusing")
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	s := t.session()
	bare, err := s.turnText(ctx, t.env(), "rev-parse", "--is-bare-repository")
	if err != nil || bare != "true" {
		return errors.New("the turn store is not a bare repository")
	}
	got, err := s.turnText(ctx, t.env(), "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	if got != format {
		return errors.New("the turn store uses another object format than the repository")
	}
	t.format = got
	return nil
}

func (t *TurnStore) session() *session { return &session{g: t.g, dir: t.dir} }

// env points git at the store alone: no alternates, so every read proves the
// store holds the object itself.
func (t *TurnStore) env() []string { return []string{"GIT_DIR=" + t.dir} }

// TurnRefName returns refs/turns/<tree-hash>/<seq> for a work tree root, where
// <tree-hash> is the SHA-256 of the root's symlink-resolved path.
func TurnRefName(workTree string, seq int) string {
	sum := sha256.Sum256([]byte(realPath(workTree)))
	return "refs/turns/" + hex.EncodeToString(sum[:]) + "/" + strconv.Itoa(seq)
}

// UpdateTurnRef points ref (a name from TurnRefName) at a turn record. It
// refuses to move a ref that already exists.
func (t *TurnStore) UpdateTurnRef(ctx context.Context, ref, record string) error {
	if !turnRefRe.MatchString(ref) {
		return fmt.Errorf("not a turn ref: %q", sanitize(ref, 80))
	}
	if !objectIDRe.MatchString(record) {
		return fmt.Errorf("not an object id: %q", sanitize(record, 80))
	}
	_, err := t.session().turnMust(ctx, t.env(), nil, "update-ref", ref, record, "")
	return err
}

// ListTurnRefs returns the full names of every ref under refs/turns/.
func (t *TurnStore) ListTurnRefs() ([]string, error) {
	ctx := context.Background()
	out, err := t.session().turnMust(ctx, t.env(), nil, "for-each-ref", "--format=%(refname)", "refs/turns/")
	if err != nil {
		return nil, err
	}
	var refs []string
	for _, line := range strings.Split(string(out), "\n") {
		if line != "" {
			refs = append(refs, line)
		}
	}
	return refs, nil
}

// DeleteTurnRefs deletes the given refs/turns/ refs in one transaction.
func (t *TurnStore) DeleteTurnRefs(refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	var b strings.Builder
	for _, ref := range refs {
		if !turnRefRe.MatchString(ref) {
			return fmt.Errorf("not a turn ref: %q", sanitize(ref, 80))
		}
		b.WriteString("delete " + ref + "\n")
	}
	_, err := t.session().turnMust(context.Background(), t.env(), []byte(b.String()), "update-ref", "--stdin")
	return err
}

// HasRecord reports whether the store itself holds the commit (cat-file -e
// with no alternates). Any failure other than "absent" is an error.
func (t *TurnStore) HasRecord(commit string) (bool, error) {
	if !objectIDRe.MatchString(commit) {
		return false, fmt.Errorf("not an object id: %q", sanitize(commit, 80))
	}
	r, err := t.session().runIO(context.Background(), t.env(), nil, nil, "cat-file", "-e", commit)
	if err != nil {
		return false, err
	}
	switch r.code {
	case 0:
		return true, nil
	case 1:
		return false, nil
	default:
		return false, gitFailed("cat-file", r)
	}
}

// recordTrees returns the before and after trees of a turn record; a side the
// record does not have is the empty tree.
func (t *TurnStore) recordTrees(ctx context.Context, record string) (before, after string, err error) {
	if !objectIDRe.MatchString(record) {
		return "", "", fmt.Errorf("not an object id: %q", sanitize(record, 80))
	}
	s := t.session()
	r, err := s.runIO(ctx, t.env(), nil, nil, "rev-parse", "--verify", "--quiet", record+"^{commit}")
	if err != nil {
		return "", "", err
	}
	if r.code != 0 {
		return "", "", ErrTurnSnapshotMissing
	}
	empty, err := s.turnText(ctx, t.env(), "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return "", "", err
	}
	side := func(name string) (string, error) {
		r, err := s.runIO(ctx, t.env(), nil, nil, "rev-parse", "--verify", "--quiet", record+":"+name)
		if err != nil {
			return "", err
		}
		if r.code != 0 {
			return empty, nil
		}
		return strings.TrimSpace(string(r.out)), nil
	}
	if before, err = side("before"); err != nil {
		return "", "", err
	}
	if after, err = side("after"); err != nil {
		return "", "", err
	}
	return before, after, nil
}

// DiffTurn returns the patch of a turn record, read from the store alone, with
// the same cap and cleaning as Diff.
func (t *TurnStore) DiffTurn(ctx context.Context, record string, maxBytes int) (*DiffResult, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultDiffBytes
	}
	before, after, err := t.recordTrees(ctx, record)
	if err != nil {
		return nil, err
	}
	buf := &capBuf{max: maxBytes}
	args := append(append([]string{"diff-tree", "-p", "-r"}, diffArgs...), before, after)
	r, err := t.session().runIO(ctx, t.env(), nil, buf, args...)
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		return nil, gitFailed("diff-tree", r)
	}
	return &DiffResult{Text: cleanDiff(buf.buf.String()), Truncated: buf.truncated}, nil
}

// DiffTurnStat lists the files of a turn record with added and deleted line
// counts, capped like DiffStat.
func (t *TurnStore) DiffTurnStat(ctx context.Context, record string) (stats []FileStat, truncated bool, err error) {
	before, after, err := t.recordTrees(ctx, record)
	if err != nil {
		return nil, false, err
	}
	args := append(append([]string{"diff-tree", "-r", "--numstat", "-z"}, diffArgs...), before, after)
	r, err := t.session().runIO(ctx, t.env(), nil, nil, args...)
	if err != nil {
		return nil, false, err
	}
	if r.code != 0 {
		return nil, false, gitFailed("diff-tree", r)
	}
	truncated = r.truncated
	for _, rec := range strings.Split(string(r.out), "\x00") {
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
	return stats, truncated, nil
}

// GC repacks the store and prunes what no turn ref reaches, base trees
// included. It runs without the source repository in its environment, so it
// cannot touch the source.
func (t *TurnStore) GC(ctx context.Context) error { return t.tidy(ctx, nil, "now") }

const (
	turnTidyTime  = 5 * time.Minute
	turnTidyGrace = "10.minutes.ago"
	turnTidyLeft  = time.Hour
)

func (t *TurnStore) Tidy(ctx context.Context, bases []string) error {
	return t.tidy(ctx, bases, turnTidyGrace)
}

func (t *TurnStore) tidy(ctx context.Context, bases []string, expire string) error {
	s := t.session()
	s.limit = turnTidyTime
	killed, _ := filepath.Glob(filepath.Join(t.dir, "objects", "pack", ".tmp-*"))
	for _, p := range killed {
		if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() && time.Since(info.ModTime()) > turnTidyLeft {
			_ = os.Remove(p)
		}
	}
	if _, err := s.turnMust(ctx, t.env(), nil, "repack", "-A", "-d", "-q"); err != nil {
		return err
	}
	now := time.Now()
	for _, b := range bases {
		if !objectIDRe.MatchString(b) {
			return fmt.Errorf("not an object id: %q", sanitize(b, 80))
		}
		err := os.Chtimes(filepath.Join(t.dir, "objects", b[:2], b[2:]), now, now)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("could not keep a base tree: %w", err)
		}
	}
	_, err := s.turnMust(ctx, t.env(), nil, "prune", "--expire="+expire)
	return err
}

func (t *TurnStore) LooseObjects() int {
	files, err := os.ReadDir(filepath.Join(t.dir, "objects", "17"))
	if err != nil {
		return 0
	}
	return len(files) * 256
}

// runIO runs git like run, with -c gc.auto=0 added, optional input on stdin,
// and stdout going to w when w is not nil (result.out stays empty then).
func (s *session) runIO(ctx context.Context, env []string, stdin io.Reader, w io.Writer, args ...string) (*result, error) {
	limit := s.limit
	if limit <= 0 {
		limit = gitTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	all := append(append([]string{}, hardening...), s.extra...)
	all = append(all, "-c", "gc.auto=0")
	for _, kv := range env {
		if strings.HasPrefix(kv, "GIT_INDEX_FILE=") {
			all = append(all, "-c", "core.splitIndex=false")
		}
	}
	cmd := exec.CommandContext(ctx, "git", append(all, args...)...)
	cmd.Dir = s.dir
	cmd.WaitDelay = time.Second
	cmd.Env = append(gitEnv(), env...)
	cmd.Stdin = stdin
	var out *capBuf
	if w == nil {
		out = &capBuf{max: maxOutput}
		w = out
	}
	stderr := &capBuf{max: 4096}
	cmd.Stdout, cmd.Stderr = w, stderr
	err := cmd.Run()
	res := &result{errText: stderr.buf.String()}
	if out != nil {
		res.out, res.truncated = out.buf.Bytes(), out.truncated
	}
	if err == nil {
		return res, nil
	}
	var ee *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, errors.New("git took too long")
	case ctx.Err() != nil:
		return nil, errors.New("the request was cancelled")
	case errors.Is(err, exec.ErrNotFound):
		return nil, errors.New("git is not installed")
	case errors.As(err, &ee):
		res.code = ee.ExitCode()
		return res, nil
	default:
		return nil, errors.New("git could not be run")
	}
}

// turnMust is runIO with input bytes, a non-zero exit or a cut output turned
// into an error.
func (s *session) turnMust(ctx context.Context, env []string, stdin []byte, args ...string) ([]byte, error) {
	var in io.Reader
	if stdin != nil {
		in = bytes.NewReader(stdin)
	}
	r, err := s.runIO(ctx, env, in, nil, args...)
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		return nil, gitFailed(subcommand(args), r)
	}
	if r.truncated {
		return nil, fmt.Errorf("git %s printed too much", subcommand(args))
	}
	return r.out, nil
}

func (s *session) turnText(ctx context.Context, env []string, args ...string) (string, error) {
	out, err := s.turnMust(ctx, env, nil, args...)
	return strings.TrimSpace(string(out)), err
}
