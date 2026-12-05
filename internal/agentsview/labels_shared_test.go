package agentsview

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// Two windows hand out a letter at the same moment, each to an agent the
// other has not lettered yet: the file never gives one
// letter to two agents, and both windows end with the file's letters.
func TestTwoWindowsHandingOutTheSameLetterSettleOnTheFile(t *testing.T) {
	file := map[string]string{}
	type window struct{ local, before map[string]string }
	write := func(w *window) {
		file = mergeShared(file, w.before, w.local)
		takeShared(w.local, file)
		w.before = maps.Clone(file)
	}
	read := func(w *window) {
		takeShared(w.local, file)
		w.before = maps.Clone(file)
	}
	a := &window{local: map[string]string{"x": "F"}, before: map[string]string{}}
	b := &window{local: map[string]string{"y": "F"}, before: map[string]string{}} // has not read a's write yet
	write(a)
	write(b)
	if file["x"] != "F" || file["y"] == "F" {
		t.Fatalf("file %v: one letter for two agents, or the first window's lost", file)
	}
	if _, has := b.local["y"]; has {
		t.Fatalf("b kept F for y beside the file's F for x: %v", b.local)
	}
	b.local["y"] = "G" // b's next hand-out
	write(b)
	read(a)
	if !maps.Equal(a.local, b.local) || a.local["x"] != "F" || a.local["y"] != "G" {
		t.Errorf("a %v, b %v, file %v: the windows disagree", a.local, b.local, file)
	}
	// A letter freed in one window goes from the file; the other window's
	// own letters stay.
	delete(a.local, "y")
	write(a)
	if _, has := file["y"]; has || file["x"] != "F" {
		t.Errorf("file after a freed y: %v", file)
	}
}

// Review: the read, merge and write of the labels file
// happen under its lock, re-reading inside it: a window that can't have the
// lock writes nothing, and a write after it keeps what the other window wrote.
func TestTheLabelsFileIsWrittenUnderItsLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "labels.json")
	if _, ok := writeSharedFile(path, nil, map[string]string{"x": "F"}); !ok {
		t.Fatal("no write")
	}
	held, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	// Another window, holding the lock, writes y's letter.
	other := map[string]string{"x": "F", "y": "G"}
	data, _ := json.Marshal(map[string]any{"labels": other})
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := writeSharedFile(path, map[string]string{}, map[string]string{"z": "G"}); ok {
		t.Error("written while another window held the lock")
	}
	_ = syscall.Flock(int(held.Fd()), syscall.LOCK_UN)
	held.Close()
	now, ok := writeSharedFile(path, map[string]string{"x": "F"}, map[string]string{"x": "F", "z": "H"})
	if !ok || now["y"] != "G" || now["z"] != "H" || now["x"] != "F" {
		t.Errorf("after the lock was given back: %v (ok %v), want x F, y G, z H", now, ok)
	}
	if got := sharedLabelsOf(path); !maps.Equal(got, now) {
		t.Errorf("file %v, want %v", got, now)
	}
}
