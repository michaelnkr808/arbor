package gitwork

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The kinds of change an undo makes to one path.
const (
	TurnUndoRestore  = "restore"
	TurnUndoDelete   = "delete"
	TurnUndoRecreate = "recreate"
)

// Undo refusals and failures.
var (
	ErrTurnUndoChanged     = errors.New("files changed since the turn")
	ErrTurnUndoBlobsGone   = errors.New("the turn's snapshot is missing file contents")
	ErrTurnUndoBadJournal  = errors.New("the undo journal is not one Arbor wrote")
	turnUndoJournalVersion = 1
)

// turnUndoStep is a test seam: when set, ApplyUndo calls it at each named
// step of each file, and an error from it stops the run right there, as a
// crash would, leaving the journal and every temporary name in place. Always
// nil in the real program.
var turnUndoStep func(step, path string) error

// TurnUndoFile is one path an undo changes: what the folder must hold now
// (Now, empty when the path must be absent) and what the undo puts there
// (Want, empty when the undo deletes it).
type TurnUndoFile struct {
	Path     string
	Action   string
	NowMode  string
	Now      string
	WantMode string
	Want     string
}

// TurnUndoPlan is what an undo would do. Refused paths are left as they are;
// Changed lists files that no longer hold what the turns left, and any of
// them makes the whole undo refuse.
type TurnUndoPlan struct {
	Root    string
	Files   []TurnUndoFile
	Refused []TurnLeftOut
	Changed []string
	Diff    *DiffResult
}

// Counts returns how many files the undo restores, deletes, recreates and
// refuses.
func (p *TurnUndoPlan) Counts() (restored, deleted, recreated, refused int) {
	for _, f := range p.Files {
		switch f.Action {
		case TurnUndoRestore:
			restored++
		case TurnUndoDelete:
			deleted++
		case TurnUndoRecreate:
			recreated++
		}
	}
	return restored, deleted, recreated, len(p.Refused)
}

// Same reports whether two plans would do exactly the same: the same files
// from the same contents to the same contents, the same refusals and the same
// changed files.
func (p *TurnUndoPlan) Same(q *TurnUndoPlan) bool {
	if p == nil || q == nil || p.Root != q.Root || len(p.Files) != len(q.Files) ||
		len(p.Refused) != len(q.Refused) || len(p.Changed) != len(q.Changed) {
		return false
	}
	for i := range p.Files {
		if p.Files[i] != q.Files[i] {
			return false
		}
	}
	for i := range p.Refused {
		if p.Refused[i] != q.Refused[i] {
			return false
		}
	}
	for i := range p.Changed {
		if p.Changed[i] != q.Changed[i] {
			return false
		}
	}
	return true
}

// TurnUndoResult is what ApplyUndo did. Stopped names the file the run
// stopped at (empty when every file was undone) and Why says why. KeptAside
// lists copies left in the folder under a temporary name, so no bytes are
// lost. Displaced lists files whose bytes differed from what the turn left
// and were kept in the store (After is the blob) before they were removed.
type TurnUndoResult struct {
	Done      []string
	Stopped   string
	Why       string
	KeptAside []string
	Displaced []TurnChange
}

type turnUndoJournal struct {
	Version int                   `json:"version"`
	ID      string                `json:"id"`
	Root    string                `json:"root"`
	Started time.Time             `json:"started"`
	Files   []turnUndoJournalFile `json:"files"`
}

type turnUndoJournalFile struct {
	Path      string `json:"path"`
	Temp      string `json:"temp"`
	Displaced string `json:"displaced"`
}

// PlanUndo works out how to put the folder back to before a run of turn
// records (oldest first): per path, the earliest record's before side and
// the latest one's after side. notCaptured are the paths the records' turns
// left out; they, paths with an external filter and paths outside the folder
// are refused. Every other path must still hold what the turns left, or it
// is listed in Changed. Nothing is written to the folder or its repository.
func (t *TurnStore) PlanUndo(ctx context.Context, workTree string, records []string, notCaptured []TurnLeftOut) (*TurnUndoPlan, error) {
	s, _, err := t.openWorkTree(ctx, workTree)
	if err != nil {
		return nil, err
	}
	plan := &TurnUndoPlan{Root: s.dir}
	byPath := map[string]*TurnUndoFile{}
	var order []string
	for _, rec := range records {
		ok, err := t.HasRecord(rec)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrTurnSnapshotMissing
		}
		before, after, err := t.recordTrees(ctx, rec)
		if err != nil {
			return nil, err
		}
		changes, err := t.changes(ctx, t.session(), t.env(), before, after)
		if err != nil {
			return nil, err
		}
		for _, c := range changes {
			f := byPath[c.Path]
			if f == nil {
				f = &TurnUndoFile{Path: c.Path, WantMode: c.BeforeMode, Want: c.Before}
				byPath[c.Path] = f
				order = append(order, c.Path)
			}
			f.NowMode, f.Now = c.AfterMode, c.After
		}
	}
	sort.Strings(order)
	refused := map[string]string{}
	for _, l := range notCaptured {
		refused[l.Path] = "not captured: " + l.Reason
	}
	var items []turnItem
	for _, p := range order {
		f := byPath[p]
		if f.Now == f.Want && f.NowMode == f.WantMode {
			continue
		}
		if !safeUndoPath(p) {
			refused[p] = "outside the folder"
			continue
		}
		if _, ok := refused[p]; ok {
			continue
		}
		items = append(items, turnItem{path: p})
	}
	filtered, err := t.filteredPaths(ctx, s, nil, items)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		if name, ok := filtered[it.path]; ok {
			refused[it.path] = "uses the " + sanitize(name, 40) + " filter"
			continue
		}
		f := *byPath[it.path]
		switch {
		case f.Want == "":
			f.Action = TurnUndoDelete
		case f.Now == "":
			f.Action = TurnUndoRecreate
		default:
			f.Action = TurnUndoRestore
		}
		plan.Files = append(plan.Files, f)
	}
	for p, why := range refused {
		plan.Refused = append(plan.Refused, TurnLeftOut{Path: p, Reason: why})
	}
	sort.Slice(plan.Refused, func(i, j int) bool { return plan.Refused[i].Path < plan.Refused[j].Path })
	if err := t.checkUndoBlobs(ctx, plan.Files); err != nil {
		return nil, err
	}
	fileMode, err := undoFileMode(ctx, s)
	if err != nil {
		return nil, err
	}
	for _, f := range plan.Files {
		mode, id, err := t.currentState(ctx, s, f.Path, fileMode)
		if err != nil {
			return nil, err
		}
		if !undoSameState(mode, id, f.NowMode, f.Now, fileMode) {
			plan.Changed = append(plan.Changed, f.Path)
		}
	}
	if plan.Diff, err = t.undoDiff(ctx, plan.Files); err != nil {
		return nil, err
	}
	return plan, nil
}

func safeUndoPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\x00\\") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

func undoFileMode(ctx context.Context, s *session) (bool, error) {
	r, err := s.runIO(ctx, nil, nil, nil, "config", "--type=bool", "core.fileMode")
	if err != nil {
		return false, err
	}
	return r.code != 0 || strings.TrimSpace(string(r.out)) != "false", nil
}

func undoSameState(mode, id, wantMode, want string, fileMode bool) bool {
	if want == "" || id == "" {
		return want == "" && id == ""
	}
	if id != want {
		return false
	}
	if mode == wantMode {
		return true
	}
	return !fileMode && mode != "120000" && wantMode != "120000"
}

// checkUndoBlobs makes sure the store itself (no alternates) holds every
// blob the undo reads.
func (t *TurnStore) checkUndoBlobs(ctx context.Context, files []TurnUndoFile) error {
	var ids []string
	for _, f := range files {
		for _, id := range []string{f.Now, f.Want} {
			if id != "" {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	out, err := t.session().turnMust(ctx, t.env(), []byte(strings.Join(ids, "\n")+"\n"), "cat-file", "--batch-check")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasSuffix(line, " missing") {
			return ErrTurnUndoBlobsGone
		}
	}
	return nil
}

// currentState is what the folder holds at path now: its mode and blob id
// as git would store them, or empty for a path that is absent. A path under
// a link or a file, or a folder where a file was, reads as "changed".
func (t *TurnStore) currentState(ctx context.Context, s *session, path string, fileMode bool) (string, string, error) {
	full, err := undoTarget(s.dir, path)
	if err != nil {
		return "dir", "changed", nil
	}
	info, err := os.Lstat(full)
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	return t.stateOf(ctx, s, path, full, info, fileMode)
}

func (t *TurnStore) stateOf(ctx context.Context, s *session, path, full string, info fs.FileInfo, fileMode bool) (string, string, error) {
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(full)
		if err != nil {
			return "", "", err
		}
		id, err := s.turnMustIn(ctx, []byte(target), "hash-object", "-t", "blob", "--no-filters", "--stdin")
		return "120000", id, err
	case info.Mode().IsRegular():
		id, err := s.turnText(ctx, nil, "hash-object", "--path="+path, "--", full)
		mode := "100644"
		if fileMode && info.Mode()&0o111 != 0 {
			mode = "100755"
		}
		return mode, id, err
	}
	return "dir", "changed", nil
}

func (s *session) turnMustIn(ctx context.Context, stdin []byte, args ...string) (string, error) {
	out, err := s.turnMust(ctx, nil, stdin, args...)
	return strings.TrimSpace(string(out)), err
}

// undoTarget is the full path of a file in the folder, refused when any
// folder on the way is a link or not a folder, so a write can never land
// outside the folder.
func undoTarget(root, path string) (string, error) {
	if !safeUndoPath(path) {
		return "", errors.New("outside the folder")
	}
	parts := strings.Split(path, "/")
	cur := root
	for _, part := range parts[:len(parts)-1] {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", errors.New("a folder on the way is a link or a file")
		}
	}
	return filepath.Join(root, filepath.FromSlash(path)), nil
}

// undoDiff is the patch the undo makes: from what the folder holds now to
// what the undo puts there, read from the store alone.
func (t *TurnStore) undoDiff(ctx context.Context, files []TurnUndoFile) (*DiffResult, error) {
	from, err := t.undoTree(ctx, files, false)
	if err != nil {
		return nil, err
	}
	to, err := t.undoTree(ctx, files, true)
	if err != nil {
		return nil, err
	}
	buf := &capBuf{max: DefaultDiffBytes}
	args := append(append([]string{"diff-tree", "-p", "-r"}, diffArgs...), from, to)
	r, err := t.session().runIO(ctx, t.env(), nil, buf, args...)
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		return nil, gitFailed("diff-tree", r)
	}
	return &DiffResult{Text: cleanDiff(buf.buf.String()), Truncated: buf.truncated}, nil
}

func (t *TurnStore) undoTree(ctx context.Context, files []TurnUndoFile, want bool) (string, error) {
	dir, cleanup, err := t.tempDir()
	if err != nil {
		return "", err
	}
	defer cleanup()
	env := append(t.env(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	s := t.session()
	var b strings.Builder
	for _, f := range files {
		mode, id := f.NowMode, f.Now
		if want {
			mode, id = f.WantMode, f.Want
		}
		if id != "" {
			fmt.Fprintf(&b, "%s %s\t%s\x00", mode, id, f.Path)
		}
	}
	if b.Len() > 0 {
		if _, err := s.turnMust(ctx, env, []byte(b.String()), "update-index", "-z", "--index-info"); err != nil {
			return "", err
		}
	}
	return s.turnText(ctx, env, "write-tree")
}

// TurnCommits lists, newest first, up to five commits on the folder's HEAD
// made between start and end ("abc1234 subject"), so an undo can say that
// they stay.
func (t *TurnStore) TurnCommits(ctx context.Context, workTree string, start, end time.Time) ([]string, error) {
	s, _, err := t.openWorkTree(ctx, workTree)
	if err != nil {
		return nil, err
	}
	r, err := s.runIO(ctx, nil, nil, nil, "log", "-n", "5", "--no-show-signature", "--format=%h %s",
		"--since="+start.UTC().Format(time.RFC3339), "--until="+end.UTC().Format(time.RFC3339), "HEAD", "--")
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		return nil, nil
	}
	var out []string
	for _, l := range strings.Split(string(r.out), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, sanitize(l, 80))
		}
	}
	return out, nil
}

// UndoJournalDir is the folder that keeps a repository's undo journals,
// beside its timeline.
func (t *TurnStore) UndoJournalDir() string { return strings.TrimSuffix(t.dir, ".git") }

// ApplyUndo carries out a plan, one file at a time, each with a
// compare-and-swap in the file's own folder: the new content is written
// under a temporary name, the file is moved aside, the moved-aside copy is
// hashed, and only when it still holds what the turn left does the new
// content take its place (renames that never replace). A copy that no
// longer matches goes back, and the run stops there. A journal listing each
// file's temporary names is written and synced before any file is touched,
// and removed when the run ends, so RecoverTurnUndo can put things back
// after a crash. The index, HEAD, branches and stash are never touched.
func (t *TurnStore) ApplyUndo(ctx context.Context, plan *TurnUndoPlan) (*TurnUndoResult, error) {
	if len(plan.Changed) > 0 {
		return nil, ErrTurnUndoChanged
	}
	s, objects, err := t.openWorkTree(ctx, plan.Root)
	if err != nil {
		return nil, err
	}
	if realPath(s.dir) != realPath(plan.Root) {
		return nil, errors.New("the folder of the plan moved")
	}
	fileMode, err := undoFileMode(ctx, s)
	if err != nil {
		return nil, err
	}
	var idb [6]byte
	if _, err := rand.Read(idb[:]); err != nil {
		return nil, err
	}
	id := time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(idb[:])
	j := turnUndoJournal{Version: turnUndoJournalVersion, ID: id, Root: s.dir, Started: time.Now().UTC()}
	for i, f := range plan.Files {
		full, err := undoTarget(s.dir, f.Path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", sanitize(f.Path, 120), err)
		}
		dir := filepath.Dir(full)
		j.Files = append(j.Files, turnUndoJournalFile{
			Path:      f.Path,
			Temp:      filepath.Join(dir, fmt.Sprintf(".arbor-undo-%s-%d.new", id, i)),
			Displaced: filepath.Join(dir, fmt.Sprintf(".arbor-undo-%s-%d.old", id, i)),
		})
	}
	journal := filepath.Join(t.UndoJournalDir(), "undo-"+id+".json")
	if err := writeUndoJournal(journal, j); err != nil {
		return nil, err
	}
	if err := undoStep("journal", ""); err != nil {
		return nil, err
	}
	res := &TurnUndoResult{}
	done := undoDoneFile(journal)
	for i, f := range plan.Files {
		why, err := t.undoFile(ctx, undoRun{s: s, objects: objects, fileMode: fileMode}, f, j.Files[i], res)
		if err != nil {
			return res, err
		}
		if why != "" {
			res.Stopped, res.Why = f.Path, why
			break
		}
		res.Done = append(res.Done, f.Path)
		if err := noteUndoDone(done, f.Path); err != nil {
			return res, err
		}
		if err := undoStep("noted", f.Path); err != nil {
			return res, err
		}
	}
	if err := os.Remove(done); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, err
	}
	if err := os.Remove(journal); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, err
	}
	_ = syncFolder(filepath.Dir(journal))
	return res, nil
}

// undoDoneFile is where an undo notes each file it finished, beside its
// journal, so a recovery can name them.
func undoDoneFile(journal string) string {
	return strings.TrimSuffix(journal, ".json") + ".done"
}

func noteUndoDone(done, path string) error {
	f, err := os.OpenFile(done, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(path + "\n"); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

type undoRun struct {
	s        *session
	objects  string
	fileMode bool
}

func undoStep(step, path string) error {
	if turnUndoStep == nil {
		return nil
	}
	return turnUndoStep(step, path)
}

func writeUndoJournal(path string, j turnUndoJournal) error {
	data, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("could not create the undo journal's folder: %w", err)
	}
	if err := syncFolder(filepath.Dir(dir)); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("could not write the undo journal: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return fmt.Errorf("could not write the undo journal: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(path)
		return fmt.Errorf("could not sync the undo journal: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return syncFolder(dir)
}

func syncFolder(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// undoFile undoes one file. A non-empty reason stops the run with the file
// left as it was (or its copy kept aside and named); an error is a step that
// could not run at all. Every step works in the file's folder opened once,
// name by name without following a link, so a folder swapped for a link
// meanwhile can't send a write outside the work tree.
func (t *TurnStore) undoFile(ctx context.Context, u undoRun, f TurnUndoFile, jf turnUndoJournalFile, res *TurnUndoResult) (string, error) {
	s, fileMode := u.s, u.fileMode
	if err := undoStep("start", f.Path); err != nil {
		return "", err
	}
	if !safeUndoPath(f.Path) {
		return "it is no longer where it was (outside the folder)", nil
	}
	relDir := pathDir(f.Path)
	dir, err := openUndoDir(s.dir, relDir, f.Now == "" && f.Want != "")
	if err != nil {
		return "it is no longer where it was (" + err.Error() + ")", nil
	}
	defer dir.close()
	name, temp, aside := pathBase(f.Path), filepath.Base(jf.Temp), filepath.Base(jf.Displaced)
	rel := func(base string) string {
		if relDir == "" {
			return base
		}
		return relDir + "/" + base
	}
	defer dir.sync()
	if f.Want != "" {
		if err := t.writeUndoTemp(ctx, u, f, dir, temp); err != nil {
			_ = dir.remove(temp)
			return "its old content could not be written (" + err.Error() + ")", nil
		}
		if err := undoStep("temp", f.Path); err != nil {
			return "", err
		}
	}
	if f.Now == "" {
		if err := dir.rename(temp, name); err != nil {
			_ = dir.remove(temp)
			if errors.Is(err, fs.ErrExist) {
				return "something is at its place now, so it was left alone", nil
			}
			return "it could not be put in place (" + err.Error() + ")", nil
		}
		return "", undoStep("placed", f.Path)
	}
	if err := dir.rename(name, aside); err != nil {
		_ = dir.remove(temp)
		if errors.Is(err, fs.ErrNotExist) {
			return "it was deleted since the turn, so it was left alone", nil
		}
		return "it could not be moved aside (" + err.Error() + ")", nil
	}
	if err := undoStep("aside", f.Path); err != nil {
		return "", err
	}
	mode, id, raw, err := t.stateIn(ctx, s, f.Path, dir, aside, fileMode)
	match := err == nil && undoSameState(mode, id, f.NowMode, f.Now, fileMode)
	if err := undoStep("hashed", f.Path); err != nil {
		return "", err
	}
	if !match {
		_ = dir.remove(temp)
		if err := dir.rename(aside, name); err != nil {
			res.KeptAside = append(res.KeptAside, rel(aside))
			return "it changed while being undone, and a new file took its place; the changed copy is kept as " + rel(aside), nil
		}
		return "it changed while being undone, so it was put back as it was", nil
	}
	if f.Want != "" {
		if err := dir.rename(temp, name); err != nil {
			_ = dir.remove(temp)
			res.KeptAside = append(res.KeptAside, rel(aside))
			return "a new file appeared at its place while it was being undone; the new file stays and the turn's copy is kept as " + rel(aside), nil
		}
		if err := undoStep("placed", f.Path); err != nil {
			return "", err
		}
	} else if dir.exists(name) {
		res.KeptAside = append(res.KeptAside, rel(aside))
		return "a new file appeared at its place while it was being undone; the new file stays and the turn's copy is kept as " + rel(aside), nil
	}
	blob, err := t.keepDisplaced(ctx, u, f, raw)
	if err != nil {
		res.KeptAside = append(res.KeptAside, rel(aside))
		return "", nil
	}
	if blob != "" {
		res.Displaced = append(res.Displaced, TurnChange{Path: f.Path, AfterMode: f.NowMode, After: blob})
	}
	if err := undoStep("stored", f.Path); err != nil {
		return "", err
	}
	if err := dir.remove(aside); err != nil {
		res.KeptAside = append(res.KeptAside, rel(aside))
	}
	return "", nil
}

func pathDir(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

func pathBase(p string) string {
	return p[strings.LastIndexByte(p, '/')+1:]
}

// stateIn is the mode and blob id of the file name in dir, as stateOf says
// them for path, and its bytes (nil for a link).
func (t *TurnStore) stateIn(ctx context.Context, s *session, path string, dir *undoDir, name string, fileMode bool) (string, string, []byte, error) {
	var st unix.Stat_t
	if err := unix.Fstatat(dir.fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return "", "", nil, err
	}
	switch uint32(st.Mode) & unix.S_IFMT {
	case unix.S_IFLNK:
		buf := make([]byte, 4096)
		n, err := unix.Readlinkat(dir.fd, name, buf)
		if err != nil {
			return "", "", nil, err
		}
		if n >= len(buf) {
			return "dir", "changed", nil, nil
		}
		id, err := s.turnMustIn(ctx, buf[:n], "hash-object", "-t", "blob", "--no-filters", "--stdin")
		return "120000", id, nil, err
	case unix.S_IFREG:
		raw, err := dir.read(name)
		if err != nil {
			return "", "", nil, err
		}
		id, err := s.turnMustIn(ctx, raw, "hash-object", "--path="+path, "--stdin")
		mode := "100644"
		if fileMode && uint32(st.Mode)&0o111 != 0 {
			mode = "100755"
		}
		return mode, id, raw, err
	}
	return "dir", "changed", nil, nil
}

// undoDir is a folder of the work tree opened from the work tree's root one
// name at a time, never through a link, and kept open, so whatever is done in
// it stays in that folder even if a folder on the way becomes a link later.
type undoDir struct{ fd int }

var errUndoLinkOnTheWay = errors.New("a folder on the way is a link or a file")

func openUndoDir(root, rel string, create bool) (*undoDir, error) {
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: root, Err: err}
	}
	if rel == "" {
		return &undoDir{fd: fd}, nil
	}
	for _, part := range strings.Split(rel, "/") {
		const flags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
		next, err := unix.Openat(fd, part, flags, 0)
		if errors.Is(err, unix.ENOENT) && create {
			if err = unix.Mkdirat(fd, part, 0o777); err == nil || errors.Is(err, unix.EEXIST) {
				next, err = unix.Openat(fd, part, flags, 0)
			}
		}
		unix.Close(fd)
		switch {
		case err == nil:
			fd = next
		case errors.Is(err, unix.ELOOP), errors.Is(err, unix.ENOTDIR):
			return nil, errUndoLinkOnTheWay
		case errors.Is(err, unix.ENOENT):
			return nil, fs.ErrNotExist
		default:
			return nil, err
		}
	}
	return &undoDir{fd: fd}, nil
}

func (d *undoDir) close() { unix.Close(d.fd) }

func (d *undoDir) sync() { _ = unix.Fsync(d.fd) }

func (d *undoDir) rename(from, to string) error { return renameNoReplaceAt(d.fd, from, to) }

func (d *undoDir) remove(name string) error {
	if err := unix.Unlinkat(d.fd, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return err
	}
	return nil
}

func (d *undoDir) exists(name string) bool {
	var st unix.Stat_t
	return unix.Fstatat(d.fd, name, &st, unix.AT_SYMLINK_NOFOLLOW) == nil
}

func (d *undoDir) read(name string) ([]byte, error) {
	fd, err := unix.Openat(d.fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	return io.ReadAll(f)
}

func (d *undoDir) create(name string, perm uint32) (*os.File, error) {
	fd, err := unix.Openat(d.fd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, perm)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), name), nil
}

// writeUndoTemp writes the content the undo puts back under its temporary
// name in dir: the blob as a checkout would write it (line endings and the
// like), with its mode; a link is made as a link.
func (t *TurnStore) writeUndoTemp(ctx context.Context, u undoRun, f TurnUndoFile, dir *undoDir, temp string) error {
	if f.WantMode == "120000" {
		target, err := t.session().turnMust(ctx, t.env(), nil, "cat-file", "blob", f.Want)
		if err != nil {
			return err
		}
		return unix.Symlinkat(string(target), dir.fd, temp)
	}
	data, err := t.checkoutBytes(ctx, u, f.Path, f.Want)
	if err != nil {
		return err
	}
	perm := uint32(0o666)
	if f.WantMode == "100755" {
		perm = 0o777
	}
	out, err := dir.create(temp, perm)
	if err != nil {
		return err
	}
	if _, err := out.Write(data); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// checkoutBytes is a blob from the store as a checkout of path would write
// it (cat-file --filters with the folder's attributes; external filters are
// blanked and their paths refused before).
func (t *TurnStore) checkoutBytes(ctx context.Context, u undoRun, path, blob string) ([]byte, error) {
	env := []string{"GIT_OBJECT_DIRECTORY=" + filepath.Join(t.dir, "objects"), "GIT_ALTERNATE_OBJECT_DIRECTORIES=" + u.objects}
	buf := &bytes.Buffer{}
	r, err := u.s.runIO(ctx, env, nil, buf, "cat-file", "--filters", "--path="+path, blob)
	if err != nil {
		return nil, err
	}
	if r.code != 0 {
		return nil, gitFailed("cat-file", r)
	}
	return buf.Bytes(), nil
}

// keepDisplaced stores the moved-aside copy's bytes in the store when they
// differ from what a checkout of the turn's content would write (same blob
// once cleaned, other bytes on disk), and returns that blob; "" when the
// bytes are the turn's own.
func (t *TurnStore) keepDisplaced(ctx context.Context, u undoRun, f TurnUndoFile, raw []byte) (string, error) {
	if f.NowMode == "120000" {
		return "", nil
	}
	want, err := t.checkoutBytes(ctx, u, f.Path, f.Now)
	if err != nil {
		return "", err
	}
	if bytes.Equal(raw, want) {
		return "", nil
	}
	out, err := t.session().turnMust(ctx, t.env(), raw, "hash-object", "-w", "--no-filters", "--stdin")
	return strings.TrimSpace(string(out)), err
}

// RecordWithDisplaced returns a turn record like record with the displaced
// blobs added under displaced/<path>, so the store keeps them as long as the
// record; record itself when there are none.
func (t *TurnStore) RecordWithDisplaced(ctx context.Context, record string, displaced []TurnChange) (string, error) {
	if len(displaced) == 0 {
		return record, nil
	}
	if !objectIDRe.MatchString(record) {
		return "", fmt.Errorf("not an object id: %q", sanitize(record, 80))
	}
	dir, cleanup, err := t.tempDir()
	if err != nil {
		return "", err
	}
	defer cleanup()
	env := append(t.env(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	s := t.session()
	if _, err := s.turnMust(ctx, env, nil, "read-tree", record+"^{tree}"); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, d := range displaced {
		fmt.Fprintf(&b, "100644 %s\tdisplaced/%s\x00", d.After, d.Path)
	}
	if _, err := s.turnMust(ctx, env, []byte(b.String()), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	tree, err := s.turnText(ctx, env, "write-tree")
	if err != nil {
		return "", err
	}
	msg, err := s.turnText(ctx, env, "log", "-1", "--format=%B", record)
	if err != nil {
		return "", err
	}
	msg += "\n\ndisplaced bytes kept for " + fmt.Sprint(len(displaced)) + " files\n"
	return s.turnText(ctx, env, "-c", "user.name=Arbor", "-c", "user.email=arbor@localhost", "commit-tree", tree, "-m", msg)
}

// RecoverTurnUndo finishes an undo a crash cut short, from its journal: a
// file moved aside whose place is empty goes back, a moved-aside copy whose
// place is taken stays and is named, and temporary files are removed. Then
// the journal goes, unless a folder it names could not be looked in: then it
// stays for the next start, and the line names that folder. The line also
// names the files the undo had finished.
func RecoverTurnUndo(journal string) (string, error) {
	data, err := os.ReadFile(journal)
	if err != nil {
		return "", err
	}
	var j turnUndoJournal
	if err := json.Unmarshal(data, &j); err != nil || j.Version != turnUndoJournalVersion ||
		!filepath.IsAbs(j.Root) || filepath.Clean(j.Root) != j.Root {
		return "", ErrTurnUndoBadJournal
	}
	prefix := ".arbor-undo-" + j.ID + "-"
	for _, f := range j.Files {
		full := filepath.Join(j.Root, filepath.FromSlash(f.Path))
		dir := filepath.Dir(full)
		if !safeUndoPath(f.Path) || filepath.Dir(f.Temp) != dir || filepath.Dir(f.Displaced) != dir ||
			!strings.HasPrefix(filepath.Base(f.Temp), prefix) || !strings.HasPrefix(filepath.Base(f.Displaced), prefix) {
			return "", ErrTurnUndoBadJournal
		}
	}
	done := undoDoneFile(journal)
	inJournal := map[string]bool{}
	for _, f := range j.Files {
		inJournal[f.Path] = true
	}
	var finished []string
	if data, err := os.ReadFile(done); err == nil {
		for _, p := range strings.Split(string(data), "\n") {
			if inJournal[p] {
				finished = append(finished, p)
				inJournal[p] = false
			}
		}
	}
	var back, kept, unseen []string
	for _, f := range j.Files {
		dir, err := openUndoDir(j.Root, pathDir(f.Path), false)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			where := pathDir(f.Path)
			if where == "" {
				where = "."
			}
			unseen = append(unseen, where+" ("+err.Error()+")")
			continue
		}
		name, aside := pathBase(f.Path), filepath.Base(f.Displaced)
		if dir.exists(aside) {
			if err := dir.rename(aside, name); err == nil {
				back = append(back, f.Path)
			} else {
				kept = append(kept, relTo(j.Root, f.Displaced))
			}
		}
		err = dir.remove(filepath.Base(f.Temp))
		dir.sync()
		dir.close()
		if err != nil {
			return "", err
		}
	}
	if len(unseen) == 0 {
		if err := os.Remove(done); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err := os.Remove(journal); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		_ = syncFolder(filepath.Dir(journal))
	}
	line := "An undo in " + sanitize(j.Root, 120) + " was cut short"
	if len(finished) > 0 {
		line += "; already undone before it stopped: " + sanitize(strings.Join(finished, ", "), 200)
	}
	if len(back) == 0 && len(kept) == 0 && len(unseen) == 0 {
		line += "; nothing was left half done"
	}
	if len(back) > 0 {
		line += "; put back as they were: " + sanitize(strings.Join(back, ", "), 200)
	}
	if len(kept) > 0 {
		line += "; kept aside, look at them: " + sanitize(strings.Join(kept, ", "), 200)
	}
	if len(unseen) > 0 {
		line += "; Arbor could not look in " + sanitize(strings.Join(unseen, ", "), 200) +
			", where a copy named .arbor-undo-" + j.ID + "-* may be kept aside; the journal " + sanitize(journal, 160) + " stays and is tried again at the next start"
	}
	return line, nil
}

func relTo(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}
