package workspace

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
)

// PersonalID is the id of the built-in Personal project.
const PersonalID = "personal"

// maxImportBytes is the biggest old session.json that will be imported.
const maxImportBytes = 64 << 20 // 64 MiB

// Project is one folder Arbor knows about, or the built-in Personal project.
type Project struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Path  string    `json:"path"` // empty for Personal
	Added time.Time `json:"added"`
	// Lead is the name of the agent that is the project's lead, who keeps its
	// brief (see brief.go). Empty means the project has no lead. It is a name,
	// not a session id, so it survives a restart and a resume.
	Lead string `json:"lead,omitempty"`
	// Specialists are the names of the agents that sit under the lead (see
	// brief.go): each runs its own workers for its identity, takes direction
	// from the lead and reports to it. Names, like Lead, so they survive a
	// restart. They only count while the project has a lead.
	Specialists []string     `json:"specialists,omitempty"`
	Workers     []WorkerLink `json:"workers,omitempty"`
}

// IsPersonal reports whether this is the built-in Personal project, which has
// no folder and therefore no file tools.
func (p Project) IsPersonal() bool { return p.ID == PersonalID }

// personal is the built-in project. It is never stored in projects.json.
var personal = Project{ID: PersonalID, Name: "Personal"}

// projectsFile is the JSON shape of projects.json.
type projectsFile struct {
	Projects []Project `json:"projects"`
}

func (w *Workspace) projectsPath() string { return filepath.Join(w.home, "projects.json") }

func (w *Workspace) projectDir(id string) string {
	return filepath.Join(w.home, "projects", id)
}

// SessionPath is where a project's session.json lives (it may not exist yet).
func (w *Workspace) SessionPath(projectID string) string {
	return filepath.Join(w.projectDir(projectID), "session.json")
}

// CanonicalPath turns a folder into its absolute, symlink-free form, so the
// same folder always has the same name (on macOS /var is a link to
// /private/var, for example). The folder must exist.
func CanonicalPath(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", dir, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", dir, err)
	}
	return resolved, nil
}

// ListProjects returns Personal first, then the added folders in the order
// they were added.
func (w *Workspace) ListProjects() ([]Project, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	stored, err := w.loadProjects()
	if err != nil {
		return nil, err
	}
	return append([]Project{personal}, stored...), nil
}

// AddProject returns the project for a folder, adding it if it is new. Two
// spellings of one folder (a symlink, or different capitals on macOS) give the
// same project.
//
// Whenever the project has no session file yet, whether it is new or was
// listed already, AddProject tries to copy the folder's old
// .arbor/session.json into it (the original is only read, never changed). If
// that copy fails, the error is returned and the project stays listed; the next
// AddProject for the folder tries again.
func (w *Workspace) AddProject(dir string) (Project, error) {
	p, _, err := w.AddProjectNew(dir)
	if err != nil {
		return Project{}, err
	}
	return p, nil
}

// AddProjectNew is AddProject that also says whether this call created the
// project (false: the folder was listed already, perhaps by another window a
// moment ago). created is decided under projects.lock, so it is exact. When
// the old session's import fails, the project is still returned with the
// error, since it is listed.
func (w *Workspace) AddProjectNew(dir string) (p Project, created bool, err error) {
	p, created, err = w.addToList(dir)
	if err != nil {
		return Project{}, false, err
	}
	// The import reads a user file, so it runs without holding the lock.
	if err := w.importSession(p); err != nil {
		return p, created, fmt.Errorf("project %q was added, but its old session could not be imported: %w", p.Name, err)
	}
	return p, created, nil
}

// addToList finds or creates the stored project for a folder; created says
// it was made by this call.
func (w *Workspace) addToList(dir string) (Project, bool, error) {
	path, err := CanonicalPath(dir)
	if err != nil {
		return Project{}, false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Project{}, false, err
	}
	if !info.IsDir() {
		return Project{}, false, fmt.Errorf("%s is not a folder", path)
	}
	lock, err := w.lockHomeFile(projectsLock, errProjectsBusy)
	if err != nil {
		return Project{}, false, err
	}
	defer lock.Release()
	w.mu.Lock()
	defer w.mu.Unlock()
	stored, err := w.loadProjects()
	if err != nil {
		return Project{}, false, err
	}
	if p, ok := findByFolder(stored, path, info); ok {
		return p, false, nil
	}
	p := Project{
		ID:    uniqueID(stored, path),
		Name:  filepath.Base(path),
		Path:  path,
		Added: w.now(),
	}
	return p, true, w.saveProjects(append(stored, p))
}

// findByFolder returns the stored project for a folder. Paths that are equal
// match, and so do folders the operating system says are the same one
// (os.SameFile), which covers differing capitals on macOS.
func findByFolder(stored []Project, path string, info os.FileInfo) (Project, bool) {
	for _, p := range stored {
		if p.Path == path {
			return p, true
		}
		if other, err := os.Stat(p.Path); err == nil && os.SameFile(info, other) {
			return p, true
		}
	}
	return Project{}, false
}

// FindProject looks up a project by its exact folder. The bool is false when
// the folder has not been added.
func (w *Workspace) FindProject(dir string) (Project, bool, error) {
	path, err := CanonicalPath(dir)
	if err != nil {
		return Project{}, false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Project{}, false, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	stored, err := w.loadProjects()
	if err != nil {
		return Project{}, false, err
	}
	p, ok := findByFolder(stored, path, info)
	return p, ok, nil
}

// ProjectFor returns the project whose folder contains dir: the longest
// matching folder wins, and a match must end at a path separator, so /a/bc is
// not inside /a/b. A Claude worktree such as <repo>/.claude/worktrees/x maps to
// the repo's project this way. dir must be an absolute path (it may no longer
// exist); an empty or relative path matches nothing. On macOS, where folder
// names ignore capitals, the comparison does too. The bool is false when
// nothing matches.
func (w *Workspace) ProjectFor(dir string) (Project, bool, error) {
	if !filepath.IsAbs(dir) {
		return Project{}, false, nil
	}
	path, err := canonicalOrNearest(dir)
	if err != nil {
		return Project{}, false, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	stored, err := w.loadProjects()
	if err != nil {
		return Project{}, false, err
	}
	var best Project
	found := false
	for _, p := range stored {
		if !isInside(pathKey(path), pathKey(p.Path)) {
			continue
		}
		if !found || len(p.Path) > len(best.Path) {
			best, found = p, true
		}
	}
	return best, found, nil
}

// pathKey is the form of a path used for comparing: lowercase on macOS, whose
// default disk ignores capitals, and unchanged elsewhere.
func pathKey(path string) string {
	if runtime.GOOS == "darwin" {
		return strings.ToLower(path)
	}
	return path
}

// canonicalOrNearest is CanonicalPath for a folder that may no longer exist:
// it resolves the nearest parent that does exist and puts the missing tail
// back, so a deleted worktree still maps to the right project.
func canonicalOrNearest(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	tail := ""
	for current := abs; ; current = filepath.Dir(current) {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return filepath.Join(resolved, tail), nil
		}
		if current == filepath.Dir(current) {
			return abs, nil // reached the root without resolving anything
		}
		tail = filepath.Join(filepath.Base(current), tail)
	}
}

// isInside reports whether path is folder itself or something below it. An
// empty folder (like Personal's) never matches.
func isInside(path, folder string) bool {
	if folder == "" || path == "" {
		return false
	}
	if path == folder {
		return true
	}
	// Trimming first keeps the root folder "/" working: "/" + "/" would be "//".
	prefix := strings.TrimSuffix(folder, string(filepath.Separator)) + string(filepath.Separator)
	return strings.HasPrefix(path, prefix)
}

// ---- project groups ----
//
// A project whose folder is inside another project's folder is that project's
// child, with the same comparison as ProjectFor (a path separator boundary,
// capitals ignored on macOS, symlinks resolved). Its parent is the nearest
// such project, so groups can nest. Nothing is saved for this: it is worked
// out from the folders each time. Personal has no folder, so it is never a
// parent or a child.

// ProjectParents is the parent of every project that has one, by project id.
// It resolves each folder on disk (a folder that no longer exists is resolved
// as far as it goes), so call it off the drawing path.
func ProjectParents(projects []Project) map[string]string {
	type keyed struct {
		id, key string
	}
	var all []keyed
	for _, p := range projects {
		if p.Path == "" || p.IsPersonal() {
			continue
		}
		path := p.Path
		if resolved, err := canonicalOrNearest(path); err == nil {
			path = resolved
		}
		all = append(all, keyed{p.ID, pathKey(filepath.Clean(path))})
	}
	parents := map[string]string{}
	for _, child := range all {
		best := -1
		for i, other := range all {
			if other.id == child.id || other.key == child.key || !isInside(child.key, other.key) {
				continue
			}
			if best < 0 || len(other.key) > len(all[best].key) {
				best = i
			}
		}
		if best >= 0 {
			parents[child.id] = all[best].id
		}
	}
	return parents
}

// Family is a project's place among the others: the projects its folder is
// inside, nearest first, and the projects directly inside it, by name.
type Family struct {
	Ancestors []Project
	Children  []Project
}

// FamilyOf works out a project's ancestors and children from the stored
// folders. Personal and an unknown id have neither.
func (w *Workspace) FamilyOf(projectID string) (Family, error) {
	var f Family
	if projectID == "" || projectID == PersonalID {
		return f, nil
	}
	w.mu.Lock()
	stored, err := w.loadProjects()
	w.mu.Unlock()
	if err != nil {
		return f, err
	}
	parents := ProjectParents(stored)
	byID := map[string]Project{}
	for _, p := range stored {
		byID[p.ID] = p
	}
	seen := map[string]bool{projectID: true}
	for id := parents[projectID]; id != "" && !seen[id]; id = parents[id] {
		seen[id] = true
		f.Ancestors = append(f.Ancestors, byID[id])
	}
	for _, p := range stored {
		if parents[p.ID] == projectID {
			f.Children = append(f.Children, p)
		}
	}
	sort.SliceStable(f.Children, func(i, j int) bool { return f.Children[i].Name < f.Children[j].Name })
	return f, nil
}

// RenameProject changes a project's display name. Personal can't be renamed.
func (w *Workspace) RenameProject(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("project name is empty")
	}
	return w.updateProject(id, func(p *Project) { p.Name = name })
}

// RemoveProject takes a project off the list. Its data folder stays on disk.
func (w *Workspace) RemoveProject(id string) error {
	if id == PersonalID {
		return errors.New("the Personal project can't be removed")
	}
	lock, err := w.lockHomeFile(projectsLock, errProjectsBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	w.mu.Lock()
	defer w.mu.Unlock()
	stored, err := w.loadProjects()
	if err != nil {
		return err
	}
	var kept []Project
	for _, p := range stored {
		if p.ID != id {
			kept = append(kept, p)
		}
	}
	if len(kept) == len(stored) {
		return fmt.Errorf("no project %q", id)
	}
	return w.saveProjects(kept)
}

// updateProject applies change to one stored project and saves the list.
func (w *Workspace) updateProject(id string, change func(*Project)) error {
	if id == PersonalID {
		return errors.New("the Personal project can't be changed")
	}
	lock, err := w.lockHomeFile(projectsLock, errProjectsBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	w.mu.Lock()
	defer w.mu.Unlock()
	stored, err := w.loadProjects()
	if err != nil {
		return err
	}
	for i := range stored {
		if stored[i].ID == id {
			change(&stored[i]) // index into the slice so the change sticks
			return w.saveProjects(stored)
		}
	}
	return fmt.Errorf("no project %q", id)
}

// projects.json is shared by every Arbor window, and w.mu only keeps the
// goroutines of one window apart. So every read-modify-write of it (adding,
// changing, removing a project) also holds projects.lock in Arbor's home, the
// same kind of file lock the other shared files use: two windows never read the
// same old list and drop each other's change.
const projectsLock = "projects.lock"

var errProjectsBusy = errors.New("another Arbor window is busy with projects.json; try again")

// homeLockWait is how long a change waits for one of the home's file locks
// (projects.lock, agent_projects.lock, notify.lock). Their callers include key
// handlers on the screen thread, and a holder only reads and writes one small
// file, so the wait is short: a window that is still busy after it is
// reported ("try again") instead of freezing this one. A variable for tests.
var homeLockWait = 100 * time.Millisecond

// lockHomeFile takes the file lock name in Arbor's home, waiting up to
// homeLockWait for another holder (busy when it is still held then). It is
// always taken before w.mu, never while holding it, so a wait never stalls
// this window's other readers. Release gives it back; the operating system
// drops it when the process ends.
func (w *Workspace) lockHomeFile(name string, busy error) (*Lock, error) {
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return nil, fmt.Errorf("create folder %s: %w", w.home, err)
	}
	return flockFor(filepath.Join(w.home, name), homeLockWait, busy)
}

// setupLock is the file lock around "arbor setup"'s own state (setup.json in
// Arbor's home): an apply and an undo, or two applies, never interleave.
const setupLock = "setup.lock"

// ErrSetupBusy means another "arbor setup" (or "arbor setup --undo") holds
// the setup lock.
var ErrSetupBusy = errors.New("another arbor setup (or arbor setup --undo) is running now; try again once it is done")

// LockSetup takes the setup lock in Arbor's home (the kind of file lock
// projects.lock is), waiting up to homeLockWait; ErrSetupBusy when another
// setup still holds it. It creates Arbor's home when there is none.
func (w *Workspace) LockSetup() (*Lock, error) { return w.lockHomeFile(setupLock, ErrSetupBusy) }

// loadProjects reads projects.json. A missing file means no projects yet.
func (w *Workspace) loadProjects() ([]Project, error) {
	var file projectsFile
	_, err := readJSON(w.projectsPath(), &file)
	return file.Projects, err
}

func (w *Workspace) saveProjects(projects []Project) error {
	return writeJSON(w.projectsPath(), projectsFile{Projects: projects})
}

// uniqueID makes an id from the path that no stored project already uses. In
// the unlikely case of a clash it takes a longer piece of the hash.
func uniqueID(stored []Project, path string) string {
	for length := 6; ; length += 2 {
		id := projectIDWithHash(path, length)
		if length >= 40 || !idInUse(stored, id) {
			return id
		}
	}
}

func idInUse(stored []Project, id string) bool {
	for _, p := range stored {
		if p.ID == id {
			return true
		}
	}
	return false
}

// projectIDWithHash makes a readable, stable id: the folder name as a slug plus
// a short hash of the full path (length hex digits), so two folders called
// "app" stay apart.
func projectIDWithHash(path string, length int) string {
	sum := sha1.Sum([]byte(path))
	return slug(filepath.Base(path)) + "-" + hex.EncodeToString(sum[:])[:length]
}

// slug lowercases a name and keeps only letters, digits and single dashes.
func slug(name string) string {
	var b strings.Builder
	lastDash := true // true at the start so we never begin with a dash
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	s := strings.TrimSuffix(b.String(), "-")
	if s == "" {
		return "project"
	}
	return s
}

// importSession copies <folder>/.arbor/session.json into the project, but only
// if the project has no session yet and the old file exists. The original is
// only ever read.
// importLockWait is how long the import waits for the project's lock.
var importLockWait = 2 * time.Second

func (w *Workspace) importSession(p Project) error {
	dest := w.SessionPath(p.ID)
	if _, err := os.Lstat(dest); err == nil {
		return nil // the project already has a session
	}
	data, err := readOldSession(filepath.Join(p.Path, ".arbor"))
	if err != nil {
		return err
	}
	if data == nil {
		return nil // nothing to import
	}
	// Under the project's lock (every Arbor window saves a project's session
	// under it, open or not), check again just before writing, so a session
	// saved in the meantime is not replaced.
	lock, err := w.LockProject(p.ID, importLockWait)
	if err != nil {
		return fmt.Errorf("the old session of %s was not imported (%w); add the folder again to retry", p.Path, err)
	}
	defer lock.Release()
	if _, err := os.Lstat(dest); err == nil {
		return nil
	}
	return writeFileAtomic(dest, data)
}

// readOldSession reads session.json from an old .arbor folder. It returns nil
// data (and no error) when there is no such file. The folder and the file must
// be real, not symlinks, and the file must be a regular file under
// maxImportBytes, so a planted pipe, a link to /dev/zero or a link to some
// private file can't hang Arbor or leak into the project.
func readOldSession(arborDir string) ([]byte, error) {
	dirInfo, err := os.Lstat(arborDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !dirInfo.IsDir() {
		return nil, fmt.Errorf("%s is not a plain folder, skipped", arborDir)
	}
	path := filepath.Join(arborDir, "session.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file (a link or pipe?), skipped", path)
	}
	// O_NONBLOCK: opening a named pipe returns at once instead of waiting for
	// a writer. O_NOFOLLOW: refuse a symlink swapped in since the Lstat.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Check what was actually opened, not just what the path looked like.
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file, skipped", path)
	}
	if opened.Size() > maxImportBytes {
		return nil, fmt.Errorf("%s is too large to import", path)
	}
	// Read one byte past the limit so a file that grows is still caught.
	data, err := io.ReadAll(io.LimitReader(f, maxImportBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImportBytes {
		return nil, fmt.Errorf("%s is too large to import", path)
	}
	return data, nil
}
