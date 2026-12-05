package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// newWS returns a Workspace in a fresh temp home with a fixed clock.
func newWS(t *testing.T) *Workspace {
	t.Helper()
	w := Open(filepath.Join(t.TempDir(), "arbor"))
	w.SetClock(func() time.Time { return time.Date(2026, 11, 8, 10, 42, 0, 0, time.Local) })
	return w
}

// mkdir makes a folder inside a fresh temp dir and returns its path.
func mkdir(t *testing.T, parts ...string) string {
	t.Helper()
	dir := filepath.Join(append([]string{t.TempDir()}, parts...)...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDefaultHome(t *testing.T) {
	home, err := DefaultHome()
	if err != nil {
		t.Skip("no config dir on this machine")
	}
	if filepath.Base(home) != "arbor" {
		t.Errorf("home = %q, want a folder named arbor", home)
	}
}

func TestListProjectsAlwaysHasPersonal(t *testing.T) {
	w := newWS(t)
	list, err := w.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "personal" || !list[0].IsPersonal() || list[0].Path != "" {
		t.Fatalf("list = %+v, want only Personal", list)
	}
	if err := w.RemoveProject(PersonalID); err == nil {
		t.Error("removing Personal should fail")
	}
	if err := w.RenameProject(PersonalID, "x"); err == nil {
		t.Error("renaming Personal should fail")
	}
}

func TestAddProjectIsStableAndCanonical(t *testing.T) {
	w := newWS(t)
	dir := mkdir(t, "My Repo")
	p, err := w.AddProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "My Repo" || !strings.HasPrefix(p.ID, "my-repo-") {
		t.Errorf("project = %+v", p)
	}
	want, _ := filepath.EvalSymlinks(dir) // /var vs /private/var on macOS
	if p.Path != want {
		t.Errorf("path = %q, want %q", p.Path, want)
	}

	// Reaching the same folder through a symlink gives the same project.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	again, err := w.AddProject(link)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != p.ID {
		t.Errorf("symlink gave a new project: %q vs %q", again.ID, p.ID)
	}
	list, _ := w.ListProjects()
	if len(list) != 2 {
		t.Errorf("got %d projects, want Personal + 1", len(list))
	}
	found, ok, err := w.FindProject(dir)
	if err != nil || !ok || found.ID != p.ID {
		t.Errorf("FindProject = %+v %v %v", found, ok, err)
	}
	_, ok, _ = w.FindProject(mkdir(t, "other"))
	if ok {
		t.Error("FindProject found a folder that was never added")
	}
}

func TestSameNameDifferentFoldersGetDifferentIDs(t *testing.T) {
	w := newWS(t)
	a, _ := w.AddProject(mkdir(t, "app"))
	b, _ := w.AddProject(mkdir(t, "app"))
	if a.ID == b.ID {
		t.Errorf("both got id %q", a.ID)
	}
}

func TestAddProjectMissingFolder(t *testing.T) {
	w := newWS(t)
	if _, err := w.AddProject(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Error("expected an error for a missing folder")
	}
}

func TestRenameRemove(t *testing.T) {
	w := newWS(t)
	p, _ := w.AddProject(mkdir(t, "repo"))
	if err := w.RenameProject(p.ID, "  Nice Name "); err != nil {
		t.Fatal(err)
	}
	list, _ := w.ListProjects()
	got := list[1]
	if got.Name != "Nice Name" || got.Added.IsZero() {
		t.Errorf("project = %+v", got)
	}
	if err := w.RenameProject("missing", "x"); err == nil {
		t.Error("renaming an unknown project should fail")
	}
	if err := w.RenameProject(p.ID, "  "); err == nil {
		t.Error("an empty name should fail")
	}

	// Removing keeps the data folder.
	dataDir := w.projectDir(p.ID)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := w.RemoveProject(p.ID); err != nil {
		t.Fatal(err)
	}
	list, _ = w.ListProjects()
	if len(list) != 1 {
		t.Errorf("project still listed: %+v", list)
	}
	if _, err := os.Stat(dataDir); err != nil {
		t.Errorf("data folder was removed: %v", err)
	}
	if err := w.RemoveProject(p.ID); err == nil {
		t.Error("removing twice should fail")
	}
}

func TestProjectForPathBoundary(t *testing.T) {
	w := newWS(t)
	root := mkdir(t)
	b := filepath.Join(root, "b")
	bc := filepath.Join(root, "bc")
	inner := filepath.Join(b, "inner")
	for _, d := range []string{b, bc, inner, filepath.Join(b, ".claude", "worktrees", "x")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pb, _ := w.AddProject(b)

	// A worktree under the repo maps to the repo.
	got, ok, err := w.ProjectFor(filepath.Join(b, ".claude", "worktrees", "x"))
	if err != nil || !ok || got.ID != pb.ID {
		t.Errorf("worktree: %+v %v %v", got, ok, err)
	}
	// The folder itself matches.
	if got, ok, _ := w.ProjectFor(b); !ok || got.ID != pb.ID {
		t.Errorf("folder itself: %+v %v", got, ok)
	}
	// /root/bc must not match /root/b.
	if _, ok, _ := w.ProjectFor(bc); ok {
		t.Error("bc matched b")
	}
	// The longest prefix wins.
	pi, _ := w.AddProject(inner)
	if got, _, _ := w.ProjectFor(inner); got.ID != pi.ID {
		t.Errorf("nested: got %q, want the inner project", got.ID)
	}
	// A folder that no longer exists still maps by its path.
	gone := filepath.Join(b, "deleted")
	if got, ok, _ := w.ProjectFor(gone); !ok || got.ID != pb.ID {
		t.Errorf("deleted folder: %+v %v", got, ok)
	}
}

func TestIsInsideRoot(t *testing.T) {
	if !isInside("/a/b", "/") {
		t.Error("everything is inside /")
	}
	if isInside("/a/bc", "/a/b") {
		t.Error("/a/bc is not inside /a/b")
	}
}

func TestImportSessionCopiesButNeverTouchesOriginal(t *testing.T) {
	w := newWS(t)
	dir := mkdir(t, "repo")
	old := filepath.Join(dir, ".arbor", "session.json")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte(`{"old":"session"}`)
	if err := os.WriteFile(old, content, 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(old)

	p, err := w.AddProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile(w.SessionPath(p.ID))
	if err != nil || string(copied) != string(content) {
		t.Fatalf("copy = %q, %v", copied, err)
	}
	after, err := os.Stat(old)
	if err != nil || !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Errorf("original changed: %v %v", after, err)
	}
	if got, _ := os.ReadFile(old); string(got) != string(content) {
		t.Error("original content changed")
	}

	// A later add must not overwrite a newer session.
	if err := os.WriteFile(w.SessionPath(p.ID), []byte("newer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.AddProject(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(w.SessionPath(p.ID)); string(got) != "newer" {
		t.Errorf("session overwritten: %q", got)
	}
}

func TestReAddDoesNotReimportOverExistingSession(t *testing.T) {
	w := newWS(t)
	dir := mkdir(t, "repo")
	writeOldSession(t, dir, "old")
	p, err := w.AddProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The project's own session moves on; then it is removed and re-added.
	if err := os.WriteFile(w.SessionPath(p.ID), []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.RemoveProject(p.ID); err != nil {
		t.Fatal(err)
	}
	again, err := w.AddProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != p.ID {
		t.Fatalf("id changed: %q vs %q", again.ID, p.ID)
	}
	if got, _ := os.ReadFile(w.SessionPath(p.ID)); string(got) != "existing" {
		t.Errorf("session = %q, want existing (the old file must not be imported again)", got)
	}
}

// writeOldSession creates <dir>/.arbor/session.json with the given text.
func writeOldSession(t *testing.T, dir, text string) string {
	t.Helper()
	old := filepath.Join(dir, ".arbor", "session.json")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return old
}

func TestImportRetriedForListedProjectWithoutSession(t *testing.T) {
	w := newWS(t)
	dir := mkdir(t, "repo")
	p, err := w.AddProject(dir) // nothing to import yet
	if err != nil {
		t.Fatal(err)
	}
	writeOldSession(t, dir, "late")
	if _, err := w.AddProject(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(w.SessionPath(p.ID)); string(got) != "late" {
		t.Errorf("session = %q, want late", got)
	}
}

func TestImportRefusesFIFO(t *testing.T) {
	w := newWS(t)
	dir := mkdir(t, "repo")
	if err := os.MkdirAll(filepath.Join(dir, ".arbor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, ".arbor", "session.json"), 0o600); err != nil {
		t.Skip("cannot make a FIFO here")
	}
	done := make(chan error, 1)
	go func() { _, err := w.AddProject(dir); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO should be refused")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("AddProject hung on a FIFO")
	}
	list, _ := w.ListProjects()
	if len(list) != 2 {
		t.Error("the project should stay listed after a failed import")
	}
}

func TestImportRefusesSymlink(t *testing.T) {
	w := newWS(t)
	dir := mkdir(t, "repo")
	secret := filepath.Join(t.TempDir(), "secret.json")
	if err := os.WriteFile(secret, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".arbor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, ".arbor", "session.json")); err != nil {
		t.Fatal(err)
	}
	p, err := w.AddProject(dir)
	if err == nil {
		t.Error("a symlink should be refused")
	}
	if _, statErr := os.Stat(w.SessionPath(p.ID)); statErr == nil {
		t.Error("the private file was copied in")
	}
}

func TestImportRefusesOversize(t *testing.T) {
	w := newWS(t)
	dir := mkdir(t, "repo")
	old := writeOldSession(t, dir, "")
	if err := os.Truncate(old, maxImportBytes+1); err != nil { // sparse, costs no disk
		t.Fatal(err)
	}
	if _, err := w.AddProject(dir); err == nil {
		t.Error("an oversize file should be refused")
	}
}

func TestNoImportWhenNoOldSession(t *testing.T) {
	w := newWS(t)
	p, err := w.AddProject(mkdir(t, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.SessionPath(p.ID)); err == nil {
		t.Error("a session appeared from nowhere")
	}
}

// readLog is the text of one day's log file, read straight from disk.
func readLog(t *testing.T, w *Workspace, day string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(w.logDir(), day+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLogAppend(t *testing.T) {
	w := newWS(t)
	if err := w.Append("Arbor", "Worker \"run tests\" finished"); err != nil {
		t.Fatal(err)
	}
	if err := w.Append("Arbor", "line one\nline two\r\n\tline three"); err != nil {
		t.Fatal(err)
	}
	w.SetClock(func() time.Time { return time.Date(2026, 11, 9, 9, 5, 0, 0, time.Local) })
	if err := w.Append("Personal", "later"); err != nil {
		t.Fatal(err)
	}
	want := "- 10:42 · Arbor · Worker \"run tests\" finished\n" +
		"- 10:42 · Arbor · line one line two line three\n"
	if text := readLog(t, w, "2026-11-08"); text != want {
		t.Errorf("log = %q, want %q", text, want)
	}
	if text := readLog(t, w, "2026-11-09"); text != "- 09:05 · Personal · later\n" {
		t.Errorf("day 2 = %q", text)
	}
}

func TestLogCapsLongText(t *testing.T) {
	w := newWS(t)
	if err := w.Append("Arbor", strings.Repeat("é", 1000)); err != nil {
		t.Fatal(err)
	}
	text := readLog(t, w, "2026-11-08")
	if n := len([]rune(strings.TrimSuffix(text, "\n"))); n > 330 {
		t.Errorf("line has %d characters, want about 300", n)
	}
	if strings.Count(text, "\n") != 1 || !strings.Contains(text, "…") {
		t.Errorf("log = %q", text)
	}
}

func TestWritesLeaveNoTempFilesAndArePrivate(t *testing.T) {
	w := newWS(t)
	if _, err := w.AddProject(mkdir(t, "r")); err != nil {
		t.Fatal(err)
	}
	if err := w.Append("Arbor", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	err := filepath.WalkDir(w.home, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, ".tmp") {
			t.Errorf("leftover temp file %s", path)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() && info.Mode().Perm() != 0o700 {
			t.Errorf("folder %s has mode %v, want 0700", path, info.Mode().Perm())
		}
		if !d.IsDir() && info.Mode().Perm() != 0o600 {
			t.Errorf("file %s has mode %v, want 0600", path, info.Mode().Perm())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
