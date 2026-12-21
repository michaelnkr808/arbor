package workspace

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func dropIn(t *testing.T, w *Workspace, agent string) string {
	t.Helper()
	dir := filepath.Join(w.MailDropRoot(), agent)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAMailDropIsWrittenListedAndTakenOnce(t *testing.T) {
	w := Open(t.TempDir())
	dir := dropIn(t, w, "cx")
	other := dropIn(t, w, "cy")
	d := MailDrop{ID: NewHeldID(), Project: "p1", To: "boss", Text: "the <tests> pass & more", At: time.Now().UTC().Truncate(time.Second)}
	if err := WriteMailDrop(dir, d); err != nil {
		t.Fatal(err)
	}
	if err := WriteMailDrop(other, MailDrop{ID: NewHeldID(), To: "boss", Text: "x", At: d.At}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".leftover.tmp"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, _, err := w.MailDrops(map[string]bool{"cx": true, "absent": true}, nil, 10)
	if err != nil || len(files) != 1 || files[0].Agent != "cx" {
		t.Fatalf("files %+v err %v", files, err)
	}
	got, err := TakeMailDrop(files[0].Path)
	if err != nil || got != d {
		t.Fatalf("took %+v err %v, want %+v", got, err, d)
	}
	if _, err := TakeMailDrop(files[0].Path); !os.IsNotExist(err) {
		t.Errorf("taken twice: %v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 || left[0].Name() != ".leftover.tmp" {
		t.Errorf("left %v", left)
	}
}

func TestATakenMailDropMustBeAPlainSmallFileArborWrote(t *testing.T) {
	w := Open(t.TempDir())
	dir := dropIn(t, w, "cx")
	put := func(name, text string) string {
		p := filepath.Join(dir, name+"-boss.json")
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	id, id2 := NewHeldID(), NewHeldID()
	target := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(target, []byte(`{"id":"`+id+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, NewHeldID()+"-boss.json")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"a link":         link,
		"another id":     put(id, `{"id":"`+id2+`","to":"boss","text":"x","at":"2026-12-18T00:00:00Z"}`),
		"no time":        put(id2, `{"id":"`+id2+`","to":"boss","text":"x"}`),
		"not json":       put(NewHeldID(), "hello"),
		"larger than ok": put(NewHeldID(), strings.Repeat(" ", maxMailDropFile+1)),
	} {
		if d, err := TakeMailDrop(path); err == nil {
			t.Errorf("%s: taken %+v", name, d)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("%s: still there", name)
		}
	}
	if data, err := os.ReadFile(target); err != nil || !strings.Contains(string(data), id) {
		t.Errorf("the link's target changed: %q %v", data, err)
	}
}

const maxDropsTest = 30

func TestOnePollReadsAFewDropsPerAgentAndClearsJunk(t *testing.T) {
	w := Open(t.TempDir())
	dir := dropIn(t, w, "cx")
	for i := 0; i < maxDropsTest; i++ {
		if err := WriteMailDrop(dir, MailDrop{ID: NewHeldID(), To: "boss", Text: "x", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	junk := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(junk, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(junk, old, old); err != nil {
		t.Fatal(err)
	}
	files, _, err := w.MailDrops(map[string]bool{"cx": true}, nil, 20)
	if err != nil || len(files) != 20 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	if _, err := os.Lstat(junk); !os.IsNotExist(err) {
		t.Errorf("junk left: %v", err)
	}
}

func TestTheMailFolderOfAnAgentNoLongerListedIsRemoved(t *testing.T) {
	w := Open(t.TempDir())
	gone, kept, fresh := dropIn(t, w, "gone"), dropIn(t, w, "kept"), dropIn(t, w, "fresh")
	for _, d := range []string{gone, kept} {
		if err := WriteMailDrop(d, MailDrop{ID: NewHeldID(), To: "boss", Text: "x", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-time.Hour)
		if err := os.Chtimes(d, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.DropStaleMail(map[string]bool{"kept": true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(gone); !os.IsNotExist(err) {
		t.Errorf("the ended agent's folder is still there: %v", err)
	}
	for _, d := range []string{kept, fresh} {
		if _, err := os.Lstat(d); err != nil {
			t.Errorf("%s: %v", d, err)
		}
	}
}

func TestDropsAreListedInTheOrderTheyWereSent(t *testing.T) {
	w := Open(t.TempDir())
	dir := dropIn(t, w, "cx")
	for i := 1; i <= 6; i++ {
		if _, err := LeaveMailDrop(dir, MailDrop{Project: "p1", To: "boss", Text: strconv.Itoa(i), At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	files, _, err := w.MailDrops(map[string]bool{"cx": true}, nil, 20)
	if err != nil || len(files) != 6 {
		t.Fatalf("%d files, %v", len(files), err)
	}
	for i, f := range files {
		d, err := TakeMailDrop(f.Path)
		if err != nil || d.Text != strconv.Itoa(i+1) {
			t.Errorf("drop %d: %+v %v", i, d, err)
		}
	}
}

func TestDropsAreTakenInTurnAcrossSendersAndNotForAFullMailbox(t *testing.T) {
	w := Open(t.TempDir())
	busy, quiet := dropIn(t, w, "busy"), dropIn(t, w, "quiet")
	for i := 0; i < 25; i++ {
		if _, err := LeaveMailDrop(busy, MailDrop{To: "full", Text: "x", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		if _, err := LeaveMailDrop(busy, MailDrop{To: "idle", Text: "b", At: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LeaveMailDrop(quiet, MailDrop{To: "idle", Text: "q", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	files, waiting, err := w.MailDrops(map[string]bool{"busy": true, "quiet": true}, map[string]bool{"full": true}, 2)
	if err != nil || len(files) != 2 {
		t.Fatalf("%+v %v", files, err)
	}
	if files[0].Agent != "busy" || files[0].To != "idle" || files[1].Agent != "quiet" {
		t.Errorf("taken %+v", files)
	}
	if len(waiting["busy"]) != 1 || waiting["busy"][0] != "full" {
		t.Errorf("waiting %v", waiting)
	}
	files, _, _ = w.MailDrops(map[string]bool{"busy": true, "quiet": true}, nil, 4)
	if len(files) != 4 || files[0].Agent != "busy" || files[1].Agent != "quiet" || files[2].Agent != "busy" || files[3].Agent != "busy" {
		t.Errorf("round robin %+v", files)
	}
}
