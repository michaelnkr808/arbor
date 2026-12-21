package gitwork

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Refusals: folders that get no turns, with the reason to show.
var (
	ErrTurnsNotGit   = errors.New("the folder is not a git work tree")
	ErrTurnsBare     = errors.New("the folder is a bare repository")
	ErrTurnsSparse   = errors.New("the folder is a sparse checkout")
	ErrTurnsNotTop   = errors.New("the folder is not the top of its git work tree")
	ErrTurnsBaseGone = errors.New("the previous base tree is no longer in the turn store")
)

// Capture limits. Variables so tests can lower them.
var (
	turnUntrackedMax int64 = 5 << 20
	turnTrackedMax   int64 = largeUntracked
	turnBudgetBytes  int64 = 256 << 20
	turnBudgetTime         = 15 * time.Second
	turnAttempts           = 3
	turnListLimit          = 64 << 20
	// turnAfterAdd is a test seam: when set, Capture calls it after each
	// pass has added the folder to the temporary index. Always nil in the
	// real program.
	turnAfterAdd func(pass int)
)

// TurnChange is one path a turn changed. A side the path did not have is
// empty (no mode, no blob).
type TurnChange struct {
	Path       string
	BeforeMode string
	Before     string
	AfterMode  string
	After      string
}

// TurnLeftOut is a path the capture did not read, with the reason. It keeps
// the previous base's entry.
type TurnLeftOut struct {
	Path   string
	Reason string
}

// TurnCapture is what Capture returns.
type TurnCapture struct {
	Base       string // the new base tree, kept by the caller for the next capture
	Record     string // the turn record commit; empty for a baseline
	Changes    []TurnChange
	LeftOut    []TurnLeftOut
	Incomplete int // files that kept changing while being read
	Start, End time.Time
}

// Capture reads the work tree whose top is workTree into the store and
// returns its new base tree. With a previous base tree it also writes a turn
// record holding the before and after blobs of every changed path, so the
// record reads back with the store alone. Without one it only takes a
// baseline from a copy of the work tree's index. Nothing is written into the
// work tree or its repository: the index is a copy under Arbor's home and new
// objects go to the store, with the repository's objects reachable only
// through the environment.
func (t *TurnStore) Capture(ctx context.Context, workTree, prevBase string) (*TurnCapture, error) {
	c := &TurnCapture{Start: time.Now()}
	if prevBase != "" && !objectIDRe.MatchString(prevBase) {
		return nil, fmt.Errorf("not an object id: %q", sanitize(prevBase, 80))
	}
	s, objects, err := t.openWorkTree(ctx, workTree)
	if err != nil {
		return nil, err
	}
	idx, orig, cleanup, err := t.copyIndex(ctx, s)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	env := []string{
		"GIT_INDEX_FILE=" + idx,
		"GIT_OBJECT_DIRECTORY=" + filepath.Join(t.dir, "objects"),
		"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + objects,
	}
	if err := t.clearAssumeUnchanged(ctx, s, env); err != nil {
		return nil, err
	}
	if prevBase != "" {
		r, err := s.runIO(ctx, env, nil, nil, "cat-file", "-e", prevBase+"^{tree}")
		if err != nil {
			return nil, err
		}
		if r.code != 0 {
			return nil, ErrTurnsBaseGone
		}
		if _, err := s.turnMust(ctx, env, nil, "read-tree", "--reset", prevBase); err != nil {
			return nil, err
		}
	}
	var hashed int64
	for pass := 1; ; pass++ {
		left, err := t.addPass(ctx, s, env, orig, prevBase, c.Start, &hashed)
		if err != nil {
			return nil, err
		}
		if turnAfterAdd != nil {
			turnAfterAdd(pass)
		}
		moved, err := t.moved(ctx, s, env, orig, left)
		if err != nil {
			return nil, err
		}
		c.LeftOut = left
		if moved == 0 {
			break
		}
		if pass >= turnAttempts {
			c.Incomplete = moved
			break
		}
	}
	if c.Base, err = s.turnText(ctx, env, "write-tree"); err != nil {
		return nil, err
	}
	if prevBase == "" {
		c.End = time.Now()
		return c, nil
	}
	if c.Changes, err = t.changes(ctx, s, env, prevBase, c.Base); err != nil {
		return nil, err
	}
	if err := t.copyBlobs(ctx, s, env, c.Changes); err != nil {
		return nil, err
	}
	if c.Record, err = t.writeRecord(ctx, c.Changes, prevBase, c.Base); err != nil {
		return nil, err
	}
	c.End = time.Now()
	return c, nil
}

// openWorkTree refuses what gets no turns and returns a session at the top of
// the work tree and its repository's object folder, quoted for
// GIT_ALTERNATE_OBJECT_DIRECTORIES.
func (t *TurnStore) openWorkTree(ctx context.Context, workTree string) (*session, string, error) {
	if !filepath.IsAbs(workTree) {
		return nil, "", errors.New("the folder must be an absolute path")
	}
	real := realPath(workTree)
	s, err := t.g.open(ctx, real)
	if err != nil {
		return nil, "", err
	}
	r, err := s.runIO(ctx, nil, nil, nil, "rev-parse", "--is-inside-work-tree", "--is-bare-repository")
	if err != nil {
		return nil, "", err
	}
	lines := strings.Fields(string(r.out))
	if r.code != 0 || len(lines) != 2 {
		return nil, "", ErrTurnsNotGit
	}
	if lines[1] == "true" {
		return nil, "", ErrTurnsBare
	}
	if lines[0] != "true" {
		return nil, "", ErrTurnsNotGit
	}
	top, err := s.turnText(ctx, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, "", ErrTurnsNotGit
	}
	if realPath(top) != real {
		return nil, "", ErrTurnsNotTop
	}
	if err := t.refuseSparse(ctx, s); err != nil {
		return nil, "", err
	}
	format, err := s.turnText(ctx, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return nil, "", err
	}
	if format != t.format {
		return nil, "", errors.New("the repository uses another object format than its turn store")
	}
	objects, err := s.turnText(ctx, nil, "rev-parse", "--git-path", "objects")
	if err != nil {
		return nil, "", err
	}
	if !filepath.IsAbs(objects) {
		objects = filepath.Join(real, objects)
	}
	if strings.ContainsAny(objects, "\"\\\n\r") {
		return nil, "", errors.New("the repository's path has characters git cannot take in an object path list")
	}
	if strings.Contains(objects, string(filepath.ListSeparator)) {
		objects = "\"" + objects + "\""
	}
	return s, objects, nil
}

// refuseSparse refuses a sparse checkout: core.sparseCheckout, a sparse
// index, or any skip-worktree entry.
func (t *TurnStore) refuseSparse(ctx context.Context, s *session) error {
	for _, key := range []string{"core.sparseCheckout", "index.sparse"} {
		r, err := s.runIO(ctx, nil, nil, nil, "config", "--type=bool", key)
		if err != nil {
			return err
		}
		if r.code == 0 && strings.TrimSpace(string(r.out)) == "true" {
			return ErrTurnsSparse
		}
	}
	scan := &skipScan{}
	r, err := s.runIO(ctx, nil, nil, scan, "ls-files", "-t", "-z")
	if err != nil {
		return err
	}
	if r.code != 0 {
		return gitFailed("ls-files", r)
	}
	if scan.found {
		return ErrTurnsSparse
	}
	return nil
}

// skipScan reads ls-files -t -z output and notes any skip-worktree ("S ")
// entry without keeping the listing.
type skipScan struct {
	pos   int
	first byte
	found bool
}

func (w *skipScan) Write(p []byte) (int, error) {
	for _, b := range p {
		if b == 0 {
			w.pos = 0
			continue
		}
		if w.pos == 0 {
			w.first = b
		}
		if w.pos == 1 && w.first == 'S' && b == ' ' {
			w.found = true
		}
		w.pos++
	}
	return len(p), nil
}

// copyIndex copies the work tree's index to <home>/tmp/index-*/index keeping
// its mtime, and a second, untouched copy (orig) that stands for the person's
// own index. Only a missing index gives an empty one; any other read error
// fails the capture.
func (t *TurnStore) copyIndex(ctx context.Context, s *session) (string, string, func(), error) {
	src, err := s.turnText(ctx, nil, "rev-parse", "--git-path", "index")
	if err != nil {
		return "", "", nil, err
	}
	if !filepath.IsAbs(src) {
		src = filepath.Join(s.dir, src)
	}
	dir, cleanup, err := t.tempDir()
	if err != nil {
		return "", "", nil, err
	}
	dst := filepath.Join(dir, "index")
	orig := filepath.Join(dir, "orig")
	f, err := os.Open(src)
	if errors.Is(err, fs.ErrNotExist) {
		return dst, orig, cleanup, nil
	}
	if err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("could not read the index: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("could not read the index: %w", err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("could not read the index: %w", err)
	}
	if err := os.WriteFile(orig, data, 0o600); err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("could not copy the index: %w", err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("could not copy the index: %w", err)
	}
	if err := os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
		cleanup()
		return "", "", nil, fmt.Errorf("could not copy the index: %w", err)
	}
	return dst, orig, cleanup, nil
}

func (t *TurnStore) tempDir() (string, func(), error) {
	root := filepath.Join(t.g.home, "tmp")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", nil, fmt.Errorf("could not create Arbor's temp folder: %w", err)
	}
	dir, err := os.MkdirTemp(root, "index-")
	if err != nil {
		return "", nil, fmt.Errorf("could not create a temporary index: %w", err)
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}

// turnList runs a listing command with room for a large output.
func (s *session) turnList(ctx context.Context, env []string, args ...string) ([]string, error) {
	buf := &capBuf{max: turnListLimit}
	r, err := s.runIO(ctx, env, nil, buf, args...)
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		return nil, gitFailed(subcommand(args), r)
	}
	if buf.truncated {
		return nil, fmt.Errorf("too many changed files to list (git %s)", subcommand(args))
	}
	out := strings.Split(buf.buf.String(), "\x00")
	if n := len(out); n > 0 && out[n-1] == "" {
		out = out[:n-1]
	}
	return out, nil
}

type turnItem struct {
	path    string
	size    int64
	deleted bool
}

// addPass lists the candidates (changed paths of the temporary index first,
// then untracked ones and force-added ignored ones the base lacks), leaves out
// what must not be read, and adds the rest to the temporary index within the
// byte and time budget. A path that HEAD or the previous base lacks gets the
// rules for new files.
func (t *TurnStore) addPass(ctx context.Context, s *session, env []string, orig, prevBase string, start time.Time, hashed *int64) ([]TurnLeftOut, error) {
	raw, err := s.turnList(ctx, env, "diff-files", "--raw", "-z", "--ignore-submodules=none")
	if err != nil {
		return nil, err
	}
	untracked, err := s.turnList(ctx, env, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	forced, err := t.forcedIgnored(ctx, s, env, orig)
	if err != nil {
		return nil, err
	}
	type candidate struct {
		path    string
		indexed bool
		deleted bool
	}
	var left []TurnLeftOut
	var cands []candidate
	seen := map[string]bool{}
	for i := 0; i+1 < len(raw); i += 2 {
		meta, p := raw[i], raw[i+1]
		f := strings.Fields(strings.TrimPrefix(meta, ":"))
		if !strings.HasPrefix(meta, ":") || len(f) < 5 {
			return nil, errors.New("git diff-files printed something unexpected")
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		if f[0] == "160000" || f[1] == "160000" {
			left = append(left, TurnLeftOut{Path: p, Reason: "submodule"})
			continue
		}
		cands = append(cands, candidate{path: p, indexed: true, deleted: f[4] == "D"})
	}
	for _, p := range append(untracked, forced...) {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if strings.HasSuffix(p, "/") {
			left = append(left, TurnLeftOut{Path: strings.TrimSuffix(p, "/"), Reason: "nested repository"})
			continue
		}
		cands = append(cands, candidate{path: p})
	}
	paths := make([]string, len(cands))
	for i, c := range cands {
		paths[i] = c.path
	}
	inHead, err := t.inTree(ctx, s, env, "HEAD", paths)
	if err != nil {
		return nil, err
	}
	inBase := inHead
	if prevBase != "" {
		if inBase, err = t.inTree(ctx, s, env, prevBase, paths); err != nil {
			return nil, err
		}
	}
	var items []turnItem
	for _, c := range cands {
		isNew := !inHead[c.path] || !inBase[c.path]
		if isNew && looksSecret(c.path) {
			left = append(left, TurnLeftOut{Path: c.path, Reason: "looks like a secret"})
			continue
		}
		full := filepath.Join(s.dir, filepath.FromSlash(c.path))
		info, err := os.Lstat(full)
		deleted := c.deleted || errors.Is(err, fs.ErrNotExist)
		if deleted && !c.indexed {
			continue
		}
		if err != nil && !deleted {
			left = append(left, TurnLeftOut{Path: c.path, Reason: "could not be read"})
			continue
		}
		var size int64
		if !deleted && info.Mode().IsRegular() {
			size = info.Size()
			f, err := os.Open(full)
			if err != nil {
				left = append(left, TurnLeftOut{Path: c.path, Reason: "could not be read"})
				continue
			}
			_ = f.Close()
		}
		if isNew && size > turnUntrackedMax {
			left = append(left, TurnLeftOut{Path: c.path, Reason: fmt.Sprintf("new file bigger than %d MB", turnUntrackedMax>>20)})
			continue
		}
		if !isNew && size > turnTrackedMax {
			left = append(left, TurnLeftOut{Path: c.path, Reason: fmt.Sprintf("bigger than %d MB", turnTrackedMax>>20)})
			continue
		}
		items = append(items, turnItem{path: c.path, size: size, deleted: deleted})
	}
	filtered, err := t.filteredPaths(ctx, s, env, items)
	if err != nil {
		return nil, err
	}
	var chunk []string
	var chunkBytes int64
	flush := func() error {
		if len(chunk) == 0 {
			return nil
		}
		in := strings.Join(chunk, "\x00") + "\x00"
		chunk, chunkBytes = nil, 0
		_, err := s.turnMust(ctx, env, []byte(in), "update-index", "--add", "--remove", "-z", "--stdin")
		return err
	}
	over := ""
	for _, it := range items {
		if name, ok := filtered[it.path]; ok && !it.deleted {
			left = append(left, TurnLeftOut{Path: it.path, Reason: "uses the " + sanitize(name, 40) + " filter"})
			continue
		}
		if over == "" {
			if time.Since(start) > turnBudgetTime {
				over = "over the capture time budget"
			} else if *hashed+it.size > turnBudgetBytes {
				over = "over the capture size budget"
			}
		}
		if over != "" {
			left = append(left, TurnLeftOut{Path: it.path, Reason: over})
			continue
		}
		*hashed += it.size
		chunk = append(chunk, it.path)
		chunkBytes += it.size
		if len(chunk) >= 256 || chunkBytes >= 16<<20 {
			if err := flush(); err != nil {
				return nil, err
			}
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	sort.Slice(left, func(i, j int) bool { return left[i].Path < left[j].Path })
	return left, nil
}

// inTree reports which paths a tree-ish (HEAD or a base tree) has. A path with
// a newline, or a folder with no HEAD yet, counts as absent.
func (t *TurnStore) inTree(ctx context.Context, s *session, env []string, treeish string, paths []string) (map[string]bool, error) {
	out := map[string]bool{}
	var asked []string
	var b strings.Builder
	for _, p := range paths {
		if strings.ContainsAny(p, "\n\r") {
			continue
		}
		asked = append(asked, p)
		b.WriteString(treeish + ":" + p + "\n")
	}
	if len(asked) == 0 {
		return out, nil
	}
	buf := &capBuf{max: turnListLimit}
	r, err := s.runIO(ctx, env, strings.NewReader(b.String()), buf, "cat-file", "--batch-check")
	if err != nil {
		return nil, err
	}
	if r.code != 0 || buf.truncated {
		return nil, gitFailed("cat-file", r)
	}
	lines := strings.Split(buf.buf.String(), "\n")
	if len(lines) < len(asked) {
		return nil, errors.New("git cat-file printed something unexpected")
	}
	for i, p := range asked {
		if !strings.HasSuffix(lines[i], " missing") {
			out[p] = true
		}
	}
	return out, nil
}

// forcedIgnored lists the paths the person's own index tracks although they
// match an ignore rule (added with -f), that the temporary index lacks and
// that exist in the folder: the untracked listing never shows them.
func (t *TurnStore) forcedIgnored(ctx context.Context, s *session, env []string, orig string) ([]string, error) {
	if _, err := os.Lstat(orig); err != nil {
		return nil, nil
	}
	args := []string{"ls-files", "-z", "--cached", "--ignored", "--exclude-standard"}
	want, err := s.turnList(ctx, withIndex(env, orig), args...)
	if err != nil || len(want) == 0 {
		return nil, err
	}
	have, err := s.turnList(ctx, env, args...)
	if err != nil {
		return nil, err
	}
	got := map[string]bool{}
	for _, p := range have {
		got[p] = true
	}
	var out []string
	for _, p := range want {
		if got[p] {
			continue
		}
		if _, err := os.Lstat(filepath.Join(s.dir, filepath.FromSlash(p))); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

func withIndex(env []string, idx string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_INDEX_FILE=") {
			out = append(out, kv)
		}
	}
	return append(out, "GIT_INDEX_FILE="+idx)
}

// clearAssumeUnchanged drops the assume-unchanged bit from every entry of the
// temporary index, so an edit behind it is seen.
func (t *TurnStore) clearAssumeUnchanged(ctx context.Context, s *session, env []string) error {
	lines, err := s.turnList(ctx, env, "ls-files", "-v", "-z")
	if err != nil {
		return err
	}
	var b strings.Builder
	for _, l := range lines {
		if len(l) > 2 && l[0] >= 'a' && l[0] <= 'z' && l[1] == ' ' {
			b.WriteString(l[2:])
			b.WriteByte(0)
		}
	}
	if b.Len() == 0 {
		return nil
	}
	_, err = s.turnMust(ctx, env, []byte(b.String()), "update-index", "--no-assume-unchanged", "-z", "--stdin")
	return err
}

// filteredPaths returns the candidates whose filter attribute names a filter
// (Git LFS and the like), mapped to the filter's name.
func (t *TurnStore) filteredPaths(ctx context.Context, s *session, env []string, items []turnItem) (map[string]string, error) {
	out := map[string]string{}
	if len(items) == 0 {
		return out, nil
	}
	var b strings.Builder
	for _, it := range items {
		b.WriteString(it.path)
		b.WriteByte(0)
	}
	buf := &capBuf{max: turnListLimit}
	r, err := s.runIO(ctx, env, strings.NewReader(b.String()), buf, "check-attr", "-z", "--stdin", "filter")
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		return nil, gitFailed("check-attr", r)
	}
	if buf.truncated {
		return nil, errors.New("too many changed files to check")
	}
	f := strings.Split(buf.buf.String(), "\x00")
	for i := 0; i+2 < len(f); i += 3 {
		if v := f[i+2]; v != "unspecified" && v != "unset" {
			out[f[i]] = v
		}
	}
	return out, nil
}

// moved counts paths that changed after this pass read them: anything still
// differing from the temporary index or still untracked that was not left out.
func (t *TurnStore) moved(ctx context.Context, s *session, env []string, orig string, left []TurnLeftOut) (int, error) {
	if _, err := s.runIO(ctx, env, nil, io.Discard, "update-index", "-q", "--refresh"); err != nil {
		return 0, err
	}
	names, err := s.turnList(ctx, env, "diff-files", "--name-only", "-z", "--ignore-submodules=none")
	if err != nil {
		return 0, err
	}
	untracked, err := s.turnList(ctx, env, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return 0, err
	}
	forced, err := t.forcedIgnored(ctx, s, env, orig)
	if err != nil {
		return 0, err
	}
	skip := map[string]bool{}
	for _, l := range left {
		skip[l.Path] = true
	}
	seen := map[string]bool{}
	n := 0
	for _, p := range append(append(names, untracked...), forced...) {
		if p == "" || strings.HasSuffix(p, "/") || skip[p] || seen[p] {
			continue
		}
		seen[p] = true
		n++
	}
	return n, nil
}

// changes lists the paths that differ between two base trees with both blob
// ids. Tree and submodule sides count as absent.
func (t *TurnStore) changes(ctx context.Context, s *session, env []string, from, to string) ([]TurnChange, error) {
	raw, err := s.turnList(ctx, env, "diff-tree", "-r", "-t", "--raw", "-z", "--no-renames", from, to)
	if err != nil {
		return nil, err
	}
	var out []TurnChange
	for i := 0; i+1 < len(raw); i += 2 {
		meta, p := raw[i], raw[i+1]
		f := strings.Fields(strings.TrimPrefix(meta, ":"))
		if !strings.HasPrefix(meta, ":") || len(f) < 5 {
			return nil, errors.New("git diff-tree printed something unexpected")
		}
		c := TurnChange{Path: p}
		if blobMode(f[0]) {
			c.BeforeMode, c.Before = f[0], f[2]
		}
		if blobMode(f[1]) {
			c.AfterMode, c.After = f[1], f[3]
		}
		if c.Before == "" && c.After == "" {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

func blobMode(m string) bool {
	return m == "100644" || m == "100755" || m == "120000"
}

// copyBlobs makes the store hold every before and after blob itself: each one
// the store lacks (checked with no alternates) is read through the
// alternates and written into the store with hash-object --no-filters.
func (t *TurnStore) copyBlobs(ctx context.Context, s *session, env []string, changes []TurnChange) error {
	var ids []string
	seen := map[string]bool{}
	for _, c := range changes {
		for _, id := range []string{c.Before, c.After} {
			if id != "" && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	store := t.session()
	out, err := store.turnMust(ctx, t.env(), []byte(strings.Join(ids, "\n")+"\n"), "cat-file", "--batch-check")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(out), "\n") {
		id, rest, ok := strings.Cut(line, " ")
		if !ok || rest != "missing" {
			continue
		}
		if err := t.copyBlob(ctx, s, env, id); err != nil {
			return err
		}
	}
	return nil
}

func (t *TurnStore) copyBlob(ctx context.Context, s *session, env []string, id string) error {
	pr, pw := io.Pipe()
	readErr := make(chan error, 1)
	go func() {
		r, err := s.runIO(ctx, env, nil, pw, "cat-file", "blob", id)
		if err == nil && r.code != 0 {
			err = gitFailed("cat-file", r)
			if e, eerr := s.runIO(ctx, env, nil, nil, "cat-file", "-e", id); eerr == nil && e.code != 0 {
				err = ErrTurnsBaseGone
			}
		}
		_ = pw.CloseWithError(err)
		readErr <- err
	}()
	r, err := t.session().runIO(ctx, t.env(), pr, nil, "hash-object", "-w", "--no-filters", "--stdin")
	_ = pr.CloseWithError(io.ErrClosedPipe)
	if rerr := <-readErr; rerr != nil {
		return rerr
	}
	if err != nil {
		return err
	}
	if r.code != 0 {
		return gitFailed("hash-object", r)
	}
	if got := strings.TrimSpace(string(r.out)); got != id {
		return fmt.Errorf("copying blob %s into the turn store gave %s", sanitize(id, 64), sanitize(got, 64))
	}
	return nil
}

// writeRecord builds the turn record in the store alone: a tree with
// before/<path> and after/<path> for every change, committed with no parent.
func (t *TurnStore) writeRecord(ctx context.Context, changes []TurnChange, from, to string) (string, error) {
	dir, cleanup, err := t.tempDir()
	if err != nil {
		return "", err
	}
	defer cleanup()
	env := append(t.env(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	s := t.session()
	var b strings.Builder
	for _, c := range changes {
		if c.Before != "" {
			fmt.Fprintf(&b, "%s %s\tbefore/%s\x00", c.BeforeMode, c.Before, c.Path)
		}
		if c.After != "" {
			fmt.Fprintf(&b, "%s %s\tafter/%s\x00", c.AfterMode, c.After, c.Path)
		}
	}
	if b.Len() > 0 {
		if _, err := s.turnMust(ctx, env, []byte(b.String()), "update-index", "-z", "--index-info"); err != nil {
			return "", err
		}
	}
	tree, err := s.turnText(ctx, env, "write-tree")
	if err != nil {
		return "", err
	}
	msg := "arbor turn\n\nfrom " + from + "\nto " + to + "\n"
	return s.turnText(ctx, env, "-c", "user.name=Arbor", "-c", "user.email=arbor@localhost", "commit-tree", tree, "-m", msg)
}
