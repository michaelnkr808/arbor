package setupscan

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Snapshot is every file and folder below root: its kind, permission bits,
// size, change time and a hash of its contents. Two equal snapshots mean
// nothing below root was written.
func Snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		entry := info.Mode().String() + " " + info.ModTime().Format(time.RFC3339Nano)
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			entry += " " + hex.EncodeToString(sum[:])
		}
		out[path] = entry
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// sameSnapshot fails the test with every difference between two snapshots.
func sameSnapshot(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	var diffs []string
	for p, b := range before {
		if a, ok := after[p]; !ok {
			diffs = append(diffs, "gone: "+p)
		} else if a != b {
			diffs = append(diffs, "changed: "+p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			diffs = append(diffs, "new: "+p)
		}
	}
	sort.Strings(diffs)
	if len(diffs) > 0 {
		t.Errorf("%s changed files outside Arbor's home:\n%s", what, strings.Join(diffs, "\n"))
	}
}

func readRecord(t *testing.T, arborHome string) (Record, bool) {
	t.Helper()
	rec, found, err := LoadRecord(arborHome)
	if err != nil {
		t.Fatal(err)
	}
	return rec, found
}

func listed(t *testing.T, ws *workspace.Workspace) map[string]workspace.Project {
	t.Helper()
	list, err := ws.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]workspace.Project{}
	for _, p := range list {
		if !p.IsPersonal() {
			out[p.Path] = p
		}
	}
	return out
}

// choose runs Choose on typed answers.
func choose(folders []Folder, home, typed string) ([]string, bool, string) {
	var out strings.Builder
	paths, ok := Choose(bufio.NewReader(strings.NewReader(typed)), &out, folders, home)
	return paths, ok, out.String()
}

// setupWorld is a home with two repositories and a plain folder used lately,
// and one folder that is an Arbor project already.
func setupWorld(t *testing.T) (w *world, shop, blog, notes, old string) {
	w = newWorld(t)
	shop = w.repo("code/shop")
	blog = w.repo("code/blog")
	old = w.repo("code/old")
	notes = w.mkdir(filepath.Join(w.home, "notes"))
	w.write(filepath.Join(shop, ".arbor", "session.json"), `{"root_id":"root","nodes":{"root":{"id":"root","type":"root","status":"idle"}}}`)
	w.project(old)
	w.transcript("shop", "a1", shop, now.Add(-time.Hour))
	w.transcript("blog", "b1", blog, now.Add(-2*time.Hour))
	w.transcript("notes", "c1", notes, now.Add(-3*time.Hour))
	w.transcript("old", "d1", old, now.Add(-4*time.Hour))
	return w, shop, blog, notes, old
}

func TestChooseTicksAndAccepts(t *testing.T) {
	w, shop, blog, notes, _ := setupWorld(t)
	r := Scan(w.sys())
	var order []string
	for _, f := range r.Folders {
		order = append(order, f.Path)
	}
	if strings.Join(order, ",") != strings.Join([]string{shop, blog, notes}, ",") {
		t.Fatalf("folders %v", order)
	}
	// Untick blog (2), tick notes (3), a wrong answer in between.
	paths, ok, out := choose(r.Folders, w.home, "2\nfoo\n 3 \ny\n")
	if !ok || strings.Join(paths, ",") != shop+","+notes {
		t.Fatalf("chose %v (accepted %v):\n%s", paths, ok, out)
	}
	if !strings.Contains(out, "Now 1 folder is ticked: y adds it.") || !strings.Contains(out, "Now 2 folders are ticked: y adds them.") {
		t.Errorf("the count does not follow the ticks:\n%s", out)
	}
	if !strings.Contains(out, "Type a number from 1 to 3") || !strings.Contains(out, " 2 [ ] ~/code/blog") || !strings.Contains(out, " 3 [x] ~/notes") {
		t.Errorf("the question's answers:\n%s", out)
	}
	for _, typed := range []string{"q\n", "1\n", "", "no\n"} {
		if paths, ok, _ := choose(r.Folders, w.home, typed); ok || paths != nil {
			t.Errorf("%q: chose %v, accepted %v; want a quit", typed, paths, ok)
		}
	}
	// Several numbers at once, and y without a newline at the end.
	if paths, ok, _ := choose(r.Folders, w.home, "1,2 3\ny"); !ok || strings.Join(paths, ",") != notes {
		t.Errorf("1,2 3 then y: %v %v", paths, ok)
	}
}

func TestWriteAskingNamesWhatAddingDoes(t *testing.T) {
	w, _, _, _, _ := setupWorld(t)
	r := Scan(w.sys())
	var b strings.Builder
	Write(&b, r, w.home, now, WriteOptions{Asking: true})
	text := b.String()
	for _, want := range []string{
		"Nothing is changed until you say yes at the end.",
		" 1 [x] ~/code/shop",
		"adding it puts it on Arbor's list as project \"shop\", and copies its old Arbor session (.arbor/session.json) into Arbor's folder; the original stays",
		" 2 [x] ~/code/blog",
		"adding it puts it on Arbor's list as project \"blog\"\n",
		" 3 [ ] ~/notes",
		"Adding a project only writes to Arbor's own folder (" + w.arbor + ")",
		"no CLAUDE.md, skill, setting, worktree or conversation is changed",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the asking checklist lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "nothing was changed") || strings.Contains(text, "later version of Arbor, so") {
		t.Errorf("the asking checklist ends as if nothing would follow:\n%s", text)
	}
	b.Reset()
	Write(&b, r, w.home, now, WriteOptions{})
	if !strings.Contains(b.String(), "Nothing was changed: setup only changes something after you say yes, and its input is not a terminal.") ||
		!strings.Contains(b.String(), "Run \"arbor setup\" in a terminal") || strings.Contains(b.String(), " 1 [x]") {
		t.Errorf("not a terminal:\n%s", b.String())
	}
}

func TestSessionsStayUnlessTicked(t *testing.T) {
	w := newWorld(t)
	repo := w.repo("code/shop")
	w.card(100, "0a4b2298-7890-4313", repo, startA, "")
	w.transcript(filepath.Base(conversationDir(w.claude, repo)), "0a4b2298-7890-4313", repo, now)
	w.procs = []Proc{{PID: 100, PPID: 1, TTY: "ttys001", Start: startA, Command: "claude"}}
	var b strings.Builder
	Write(&b, Scan(w.sys()), w.home, now, WriteOptions{Asking: true})
	if !strings.Contains(b.String(), "Setup never stops a session or types into it. An unticked session stays as it runs") ||
		!strings.Contains(b.String(), " 2 [ ] conversation 0a4b2298 in ~/code/shop, running in a terminal tab") {
		t.Errorf("the sessions are not said to stay unless ticked:\n%s", b.String())
	}
}

func TestApplyAddsAndRecords(t *testing.T) {
	w, shop, blog, notes, old := setupWorld(t)
	homeBefore := Snapshot(t, w.home)
	ws := workspace.Open(w.arbor)
	oldProject := listed(t, ws)[old]

	res, err := Apply(ws, []string{shop, notes})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 2 || len(res.Already) != 0 || len(res.Failed) != 0 {
		t.Fatalf("result %+v", res)
	}
	got := listed(t, ws)
	if _, ok := got[blog]; ok {
		t.Errorf("the unticked blog was added")
	}
	for _, dir := range []string{shop, notes, old} {
		if _, ok := got[dir]; !ok {
			t.Errorf("%s is not a project", dir)
		}
	}
	// AddProject copied shop's old session in.
	if _, err := os.Stat(ws.SessionPath(got[shop].ID)); err != nil {
		t.Errorf("shop's old session was not imported: %v", err)
	}
	rec, found := readRecord(t, w.arbor)
	if !found || len(rec.Added) != 2 || rec.Added[0].Path != shop || rec.Added[1].Path != notes {
		t.Fatalf("record %+v", rec)
	}
	if !rec.Added[0].Added.Equal(got[shop].Added) || rec.Added[0].ID != got[shop].ID || rec.Added[0].Name != "shop" {
		t.Errorf("record of shop %+v, project %+v", rec.Added[0], got[shop])
	}
	if len(rec.Existed) != 1 || rec.Existed[0].ID != oldProject.ID {
		t.Errorf("existed %+v, want only %s", rec.Existed, oldProject.ID)
	}
	data, err := os.ReadFile(RecordPath(w.arbor))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil || raw["added"] == nil || raw["existed"] == nil {
		t.Errorf("setup.json: %s", data)
	}
	if info, err := os.Stat(RecordPath(w.arbor)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("setup.json mode: %v %v", info, err)
	}
	sameSnapshot(t, "apply", homeBefore, Snapshot(t, w.home))

	// A second run: a project the app added meanwhile, a folder that is a
	// project already, and a new one.
	app := w.project(blog)
	res, err = Apply(ws, []string{old, shop, w.repo("code/api")})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 1 || len(res.Already) != 2 {
		t.Fatalf("second run %+v", res)
	}
	rec, _ = readRecord(t, w.arbor)
	var added, existed []string
	for _, a := range rec.Added {
		added = append(added, filepath.Base(a.Path))
	}
	for _, k := range rec.Existed {
		existed = append(existed, k.ID)
	}
	if strings.Join(added, ",") != "shop,notes,api" {
		t.Errorf("added after the second run: %v", added)
	}
	sort.Strings(existed)
	want := []string{app.ID, oldProject.ID}
	sort.Strings(want)
	if strings.Join(existed, ",") != strings.Join(want, ",") {
		t.Errorf("existed after the second run: %v, want %v", existed, want)
	}
}

func TestApplyNeverClaimsAnExistingProject(t *testing.T) {
	w, shop, _, _, old := setupWorld(t)
	ws := workspace.Open(w.arbor)
	res, err := Apply(ws, []string{old})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 0 || len(res.Already) != 1 {
		t.Fatalf("%+v", res)
	}
	if _, found := readRecord(t, w.arbor); found {
		t.Errorf("a record with nothing added was written")
	}
	// A folder another window added after the scan is not setup's either.
	p := w.project(shop)
	res, _ = Apply(ws, []string{shop})
	if len(res.Added) != 0 || len(res.Already) != 1 || res.Already[0].ID != p.ID {
		t.Errorf("%+v", res)
	}
}

// Another window adds the folder after Apply looked it up and before Apply
// adds it: AddProjectNew says it did not create it, so it is not setup's.
func TestApplyRaceWithAnotherWindow(t *testing.T) {
	w, shop, blog, _, _ := setupWorld(t)
	ws := workspace.Open(w.arbor)
	beforeAdd = func(path string) {
		if path == shop {
			w.project(shop) // the other window
		}
	}
	defer func() { beforeAdd = nil }()
	res, err := Apply(ws, []string{shop, blog})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 1 || res.Added[0].Path != blog || len(res.Already) != 1 || res.Already[0].Path != shop {
		t.Fatalf("%+v", res)
	}
	rec, _ := readRecord(t, w.arbor)
	if len(rec.Added) != 1 || rec.Added[0].Path != blog {
		t.Errorf("record %+v", rec)
	}
}

// Each project is noted as soon as it is added, so an Apply cut short
// leaves nothing --undo does not know.
func TestApplyNotesEachAddAtOnce(t *testing.T) {
	w, shop, blog, _, _ := setupWorld(t)
	ws := workspace.Open(w.arbor)
	var seen []string
	beforeAdd = func(path string) {
		if path != blog {
			return
		}
		rec, _ := readRecord(t, w.arbor)
		for _, a := range rec.Added {
			seen = append(seen, a.Path)
		}
	}
	defer func() { beforeAdd = nil }()
	if _, err := Apply(ws, []string{shop, blog}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != shop {
		t.Errorf("before blog was added the record held %v, want shop", seen)
	}
}

// An entry in both lists (only a hand edit makes one) is never removed.
func TestUndoSkipsAProjectThatExisted(t *testing.T) {
	w, shop, _, _, _ := setupWorld(t)
	ws := workspace.Open(w.arbor)
	if _, err := Apply(ws, []string{shop}); err != nil {
		t.Fatal(err)
	}
	rec, _ := readRecord(t, w.arbor)
	rec.Existed = append(rec.Existed, KnownProject{ID: rec.Added[0].ID, Path: shop})
	if err := saveRecord(w.arbor, rec); err != nil {
		t.Fatal(err)
	}
	res, err := Undo(ws, func(workspace.Project, []string) bool { return true })
	if err != nil || len(res.Removed) != 0 || len(res.NotSetups) != 1 {
		t.Errorf("%+v %v", res, err)
	}
	if _, ok := listed(t, ws)[shop]; !ok {
		t.Errorf("a project that existed before setup was removed")
	}
}

func TestSetupLock(t *testing.T) {
	w, shop, _, _, _ := setupWorld(t)
	ws := workspace.Open(w.arbor)
	held, err := workspace.Open(w.arbor).LockSetup()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(ws, []string{shop}); !errors.Is(err, workspace.ErrSetupBusy) {
		t.Errorf("apply under another setup's lock: %v", err)
	}
	if _, ok := listed(t, ws)[shop]; ok {
		t.Errorf("apply added a project while another setup ran")
	}
	held.Release()
	if _, err := Apply(ws, []string{shop}); err != nil {
		t.Fatal(err)
	}
	held, err = workspace.Open(w.arbor).LockSetup()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Undo(ws, func(workspace.Project, []string) bool { return true }); !errors.Is(err, workspace.ErrSetupBusy) {
		t.Errorf("undo under another setup's lock: %v", err)
	}
	held.Release()
	if _, ok := listed(t, ws)[shop]; !ok {
		t.Errorf("undo removed a project while another setup ran")
	}
}

func TestDamagedRecordStopsApply(t *testing.T) {
	w, shop, _, _, _ := setupWorld(t)
	w.write(RecordPath(w.arbor), "{not json")
	ws := workspace.Open(w.arbor)
	if _, err := Apply(ws, []string{shop}); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("apply over a damaged record: %v", err)
	}
	if _, ok := listed(t, ws)[shop]; ok {
		t.Errorf("a project was added over a damaged record")
	}
	if _, err := Undo(ws, func(workspace.Project, []string) bool { return true }); err == nil {
		t.Errorf("undo over a damaged record did not fail")
	}
}

// agentIn saves a session with one agent in a project.
func agentIn(t *testing.T, ws *workspace.Workspace, id string, status tree.NodeStatus) {
	t.Helper()
	root := &tree.Node{ID: "root", Type: tree.NodeRoot, ChildrenIDs: []string{"a"}}
	agent := &tree.Node{ID: "a", ParentID: "root", Type: tree.NodeAgent, Status: status, ResumeID: "conv-1", ClaudeID: "claude:a", Kept: true}
	state := &tree.TreeState{RootID: "root", Nodes: map[string]*tree.Node{"root": root, "a": agent}}
	if err := tree.Save(ws.SessionPath(id), state); err != nil {
		t.Fatal(err)
	}
}

func TestUndo(t *testing.T) {
	w, shop, blog, notes, old := setupWorld(t)
	ws := workspace.Open(w.arbor)
	if res, err := Undo(ws, nil); err != nil || !res.Nothing {
		t.Fatalf("undo before any setup: %+v %v", res, err)
	}
	if _, err := os.Stat(w.arbor + "/setup.lock"); err == nil {
		t.Errorf("an undo with nothing to undo took the lock (and wrote)")
	}
	api := w.repo("code/api")
	if _, err := Apply(ws, []string{shop, blog, notes, api}); err != nil {
		t.Fatal(err)
	}
	got := listed(t, ws)
	agentIn(t, ws, got[blog].ID, tree.StatusRunning)  // asked: no
	agentIn(t, ws, got[notes].ID, tree.StatusWaiting) // asked: yes
	agentIn(t, ws, got[shop].ID, tree.StatusKilled)   // a killed agent does not count
	// api was removed and added again by hand: the user's now.
	if err := ws.RemoveProject(got[api].ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	w.project(api)

	homeBefore := Snapshot(t, w.home)
	var asked []string
	ask := func(p workspace.Project, why []string) bool {
		asked = append(asked, p.Name+": "+strings.Join(why, ", "))
		return p.Name == "notes"
	}
	res, err := Undo(ws, ask)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(asked, "; ") != "blog: it has 1 Arbor agent; notes: it has 1 Arbor agent" {
		t.Errorf("asked %q", asked)
	}
	now := listed(t, ws)
	for _, dir := range []string{shop, notes} {
		if _, ok := now[dir]; ok {
			t.Errorf("%s was not removed", dir)
		}
	}
	for _, dir := range []string{blog, old, api} {
		if _, ok := now[dir]; !ok {
			t.Errorf("%s was removed", dir)
		}
	}
	if len(res.Removed) != 2 || len(res.Kept) != 1 || len(res.NotSetups) != 1 || res.Left != 1 {
		t.Errorf("result %+v", res)
	}
	// The data stays in Arbor's home.
	if _, err := os.Stat(ws.SessionPath(got[notes].ID)); err != nil {
		t.Errorf("notes' saved agents went: %v", err)
	}
	rec, found := readRecord(t, w.arbor)
	if !found || len(rec.Added) != 1 || rec.Added[0].Path != blog {
		t.Errorf("record after a partial undo: %+v", rec)
	}
	sameSnapshot(t, "undo", homeBefore, Snapshot(t, w.home))

	// Again, and yes this time: the record goes.
	res, err = Undo(ws, func(workspace.Project, []string) bool { return true })
	if err != nil || len(res.Removed) != 1 || res.Left != 0 {
		t.Fatalf("second undo %+v %v", res, err)
	}
	if _, found := readRecord(t, w.arbor); found {
		t.Errorf("the record stays after a full undo")
	}
	if res, err := Undo(ws, nil); err != nil || !res.Nothing {
		t.Errorf("undo after a full undo: %+v %v", res, err)
	}
	// A project setup added that was removed since is just dropped.
	if _, err := Apply(ws, []string{shop}); err != nil {
		t.Fatal(err)
	}
	if err := ws.RemoveProject(listed(t, ws)[shop].ID); err != nil {
		t.Fatal(err)
	}
	res, err = Undo(ws, nil)
	if err != nil || len(res.Gone) != 1 || res.Left != 0 {
		t.Errorf("undo of a project removed already: %+v %v", res, err)
	}
}

func TestUndoAsksWhenAnotherWindowUsesIt(t *testing.T) {
	w, shop, blog, _, _ := setupWorld(t)
	ws := workspace.Open(w.arbor)
	if _, err := Apply(ws, []string{shop, blog}); err != nil {
		t.Fatal(err)
	}
	got := listed(t, ws)
	other := workspace.Open(w.arbor) // another window
	held, err := other.LockProject(got[shop].ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	logRole, err := other.LockProjectLog(got[blog].ID)
	if err != nil {
		t.Fatal(err)
	}
	defer logRole.Release()
	var asked []string
	res, err := Undo(ws, func(p workspace.Project, why []string) bool {
		asked = append(asked, p.Name+": "+strings.Join(why, ", "))
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(asked, "; ") != "shop: another Arbor window is using it now; blog: another Arbor window is using it now" {
		t.Errorf("asked %q", asked)
	}
	if len(res.Kept) != 2 || len(listed(t, ws)) != 3 {
		t.Errorf("kept %+v", res)
	}
}

func TestUndoAsksForFiledAgents(t *testing.T) {
	w, shop, _, _, _ := setupWorld(t)
	ws := workspace.Open(w.arbor)
	if _, err := Apply(ws, []string{shop}); err != nil {
		t.Fatal(err)
	}
	if err := ws.SetAgentFiling("work-1", listed(t, ws)[shop].ID); err != nil {
		t.Fatal(err)
	}
	var why []string
	if _, err := Undo(ws, func(_ workspace.Project, w []string) bool { why = w; return true }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(why, ", ") != "1 agent is filed under it" {
		t.Errorf("why %q", why)
	}
}

// Each removal is noted at once, so an undo cut short (Ctrl-C at a later
// question) leaves a record of only what is still on the list.
func TestUndoNotesEachRemovalAtOnce(t *testing.T) {
	w, shop, blog, notes, _ := setupWorld(t)
	ws := workspace.Open(w.arbor)
	if _, err := Apply(ws, []string{shop, blog, notes}); err != nil {
		t.Fatal(err)
	}
	agentIn(t, ws, listed(t, ws)[blog].ID, tree.StatusRunning)
	var seen []string
	if _, err := Undo(ws, func(workspace.Project, []string) bool {
		rec, _ := readRecord(t, w.arbor)
		for _, a := range rec.Added {
			seen = append(seen, filepath.Base(a.Path))
		}
		return false
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, ",") != "blog,notes" {
		t.Errorf("at blog's question the record held %v, want blog,notes (shop removed already)", seen)
	}
}
