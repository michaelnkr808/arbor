package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// held.json (held.go): written whole and private, refused whole when it
// can't be trusted, an entry Arbor would not write left out.

func heldOne(project, agent, text string, at time.Time) HeldMessage {
	return HeldMessage{ID: NewHeldID(), State: HeldWaiting, Project: project, Agent: agent, Program: "claude", Pane: "%7", PID: 42, Text: text, At: at}
}

func putHeld(t *testing.T, w *Workspace, msgs ...HeldMessage) {
	t.Helper()
	if _, err := w.ChangeHeld(func(all map[string]HeldMessage) {
		for _, m := range msgs {
			all[HeldKey(m.Project, m.Agent)] = m
		}
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHeldRoundTripPrivate(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Now().UTC().Truncate(time.Second)
	putHeld(t, w, heldOne("p1", "ag", "line one\nline two", now))
	fi, err := os.Stat(w.HeldPath())
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %04o", fi.Mode().Perm())
	}
	all, problem := w.LoadHeld()
	if problem != "" || len(all) != 1 || all[HeldKey("p1", "ag")].Text != "line one\nline two" || !all[HeldKey("p1", "ag")].At.Equal(now) {
		t.Errorf("read %+v %q", all, problem)
	}
	// The last one dropped: the file goes.
	if _, err := w.ChangeHeld(func(all map[string]HeldMessage) { delete(all, HeldKey("p1", "ag")) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.HeldPath()); !os.IsNotExist(err) {
		t.Errorf("the empty file stayed: %v", err)
	}
}

// A file others can change is refused whole, not read and not changed.
func TestHeldFileOthersCanChangeIsRefused(t *testing.T) {
	w := Open(t.TempDir())
	putHeld(t, w, heldOne("p1", "ag", "x", time.Now()))
	if err := os.Chmod(w.HeldPath(), 0o620); err != nil {
		t.Fatal(err)
	}
	all, problem := w.LoadHeld()
	if len(all) != 0 || !strings.Contains(problem, "can be changed by others") {
		t.Errorf("read %+v %q", all, problem)
	}
	if _, err := w.ChangeHeld(func(all map[string]HeldMessage) { all["x"] = HeldMessage{} }); err == nil {
		t.Error("an untrusted file was changed")
	}
}

// A file of another user's is refused.
func TestHeldFileOfAnotherUserIsRefused(t *testing.T) {
	w := Open(t.TempDir())
	putHeld(t, w, heldOne("p1", "ag", "x", time.Now()))
	old := currentUser
	currentUser = func() uint32 { return 12345 }
	t.Cleanup(func() { currentUser = old })
	if all, problem := w.LoadHeld(); len(all) != 0 || !strings.Contains(problem, "not your own file") {
		t.Errorf("read %+v %q", all, problem)
	}
}

// A file larger than the limit is refused.
func TestHeldFileTooBigIsRefused(t *testing.T) {
	w := Open(t.TempDir())
	data := []byte("{\"held\":{}," + strings.Repeat(" ", maxHeldFile) + "}")
	if err := os.WriteFile(w.HeldPath(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if all, problem := w.LoadHeld(); len(all) != 0 || !strings.Contains(problem, "larger than") {
		t.Errorf("read %+v %q", all, problem)
	}
}

// Entries Arbor would not write are left out; the others stay.
func TestHeldBadEntriesAreLeftOut(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Now().UTC()
	good := heldOne("p1", "ag", "fine", now)
	bad := map[string]HeldMessage{}
	add := func(name string, m HeldMessage) { bad[name] = m }
	m := heldOne("p1", "b1", "x", now)
	m.Pane = "7; rm -rf"
	add(HeldKey("p1", "b1"), m)
	m = heldOne("p1", "b2", "x", now)
	add("other/key", m) // the key does not match
	m = heldOne("p1", "b3", "x", now.Add(time.Hour))
	add(HeldKey("p1", "b3"), m) // from the future
	m = heldOne("p1", "b4", "  ", now)
	add(HeldKey("p1", "b4"), m) // no text
	m = heldOne("p1", "b5", strings.Repeat("x", maxHeldText+1), now)
	add(HeldKey("p1", "b5"), m) // too long
	m = heldOne("p1", "b6", "x", now)
	m.Program = "sh"
	add(HeldKey("p1", "b6"), m)
	m = heldOne("p1", "b\x1b7", "x", now)
	add(HeldKey("p1", "b\x1b7"), m)
	m = heldOne("p1", "b8", "x", now)
	m.ID = "short"
	add(HeldKey("p1", "b8"), m) // no proper id
	m = heldOne("p1", "b9", "x", now)
	m.State = "lost"
	add(HeldKey("p1", "b9"), m) // no known state
	m = heldOne("p1", "b10", "x", now)
	m.State = HeldSending
	add(HeldKey("p1", "b10"), m) // sending, but by no window
	if err := writeJSON(w.HeldPath(), heldFile{Held: map[string]HeldMessage{HeldKey("p1", "ag"): good}}); err != nil {
		t.Fatal(err)
	}
	var f heldFile
	if _, err := readJSON(w.HeldPath(), &f); err != nil {
		t.Fatal(err)
	}
	for k, v := range bad {
		f.Held[k] = v
	}
	if err := writeJSON(w.HeldPath(), f); err != nil {
		t.Fatal(err)
	}
	all, problem := w.LoadHeld()
	if problem != "" || len(all) != 1 || all[HeldKey("p1", "ag")].Text != "fine" {
		t.Errorf("read %+v %q", all, problem)
	}
}

// A damaged file is no held message, and the next change replaces it.
func TestHeldDamagedFileIsReplaced(t *testing.T) {
	w := Open(t.TempDir())
	if err := os.WriteFile(w.HeldPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if all, problem := w.LoadHeld(); len(all) != 0 || !strings.Contains(problem, "damaged") {
		t.Errorf("read %+v %q", all, problem)
	}
	putHeld(t, w, heldOne("p1", "ag", "new", time.Now()))
	if all, problem := w.LoadHeld(); problem != "" || len(all) != 1 {
		t.Errorf("read %+v %q", all, problem)
	}
}

// Messages older than heldKeep go at the next change, and the change says
// how many went.
func TestHeldOldMessagesGo(t *testing.T) {
	w := Open(t.TempDir())
	dropped, err := w.ChangeHeld(func(all map[string]HeldMessage) {
		for _, m := range []HeldMessage{heldOne("p1", "old", "x", time.Now().Add(-heldKeep-time.Hour)), heldOne("p1", "new", "y", time.Now())} {
			all[HeldKey(m.Project, m.Agent)] = m
		}
	})
	if err != nil || dropped != 1 {
		t.Fatalf("dropped %d, %v", dropped, err)
	}
	all, _ := w.LoadHeld()
	if _, ok := all[HeldKey("p1", "old")]; ok || len(all) != 1 {
		t.Errorf("read %+v", all)
	}
}

// Past maxHeld messages the oldest go, and the change says how many.
func TestHeldCapDropsTheOldestAndSaysSo(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Now()
	dropped, err := w.ChangeHeld(func(all map[string]HeldMessage) {
		for i := 0; i < maxHeld+2; i++ {
			m := heldOne("p1", fmt.Sprintf("a%d", i), "x", now.Add(-time.Duration(i)*time.Minute))
			all[HeldKey(m.Project, m.Agent)] = m
		}
	})
	if err != nil || dropped != 2 {
		t.Fatalf("dropped %d, %v", dropped, err)
	}
	all, _ := w.LoadHeld()
	if len(all) != maxHeld {
		t.Fatalf("kept %d", len(all))
	}
	for _, gone := range []string{"a100", "a101"} {
		if _, ok := all[HeldKey("p1", gone)]; ok {
			t.Errorf("the old %s stayed", gone)
		}
	}
}

// Ids are new each time and of the form the file check takes.
func TestNewHeldIDsDiffer(t *testing.T) {
	a, b := NewHeldID(), NewHeldID()
	if a == b || !heldIDForm.MatchString(a) || !heldIDForm.MatchString(b) {
		t.Errorf("ids %q %q", a, b)
	}
}

// A held.json that is a link is not followed: refused whole, with why, and
// not changed (a link to a good file, and a link loop).
func TestHeldLinkIsRefused(t *testing.T) {
	for _, loop := range []bool{false, true} {
		w := Open(t.TempDir())
		if loop {
			if err := os.Symlink(w.HeldPath(), w.HeldPath()); err != nil {
				t.Fatal(err)
			}
		} else {
			good := Open(t.TempDir())
			putHeld(t, good, heldOne("p1", "ag", "via a link", time.Now()))
			if err := os.Symlink(good.HeldPath(), w.HeldPath()); err != nil {
				t.Fatal(err)
			}
		}
		all, problem := w.LoadHeld()
		if len(all) != 0 || !strings.Contains(problem, "is a link, not a plain file") {
			t.Errorf("loop %v: read %+v %q", loop, all, problem)
		}
		if _, err := w.ChangeHeld(func(all map[string]HeldMessage) {}); err == nil {
			t.Errorf("loop %v: changed through a link", loop)
		}
	}
}

// A held.lock that is a link (to a file, or a loop) is not taken.
func TestHeldLockLinkIsRefused(t *testing.T) {
	for _, loop := range []bool{false, true} {
		w := Open(t.TempDir())
		lock := filepath.Join(w.home, heldLockFile)
		target := filepath.Join(t.TempDir(), "elsewhere")
		if loop {
			target = lock
		} else if err := os.WriteFile(target, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, lock); err != nil {
			t.Fatal(err)
		}
		_, err := w.ChangeHeld(func(all map[string]HeldMessage) {
			m := heldOne("p1", "ag", "x", time.Now())
			all[HeldKey(m.Project, m.Agent)] = m
		})
		if err == nil || !strings.Contains(err.Error(), "is a link, not a plain file") {
			t.Errorf("loop %v: err %v", loop, err)
		}
		if _, err := os.Stat(w.HeldPath()); !os.IsNotExist(err) {
			t.Errorf("loop %v: written: %v", loop, err)
		}
	}
}
