package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func noteWithFirst(token string) StartNote {
	return StartNote{Token: token, Project: "p1", Program: "claude", Name: "keen", Session: "keen", Dir: "/w", Writer: 1, WriterStart: "x", At: time.Now().UTC(),
		First: &StartFirst{Text: "Read your brief."}}
}

func TestAnOwedFirstMessageIsKeptPrivatelyAndDeletedOnceSettled(t *testing.T) {
	w := Open(t.TempDir())
	if err := w.PutStartNote(noteWithFirst("a")); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(w.startJournalPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v, err %v", info.Mode(), err)
	}
	if err := w.MarkStartFirst("a"); err != nil {
		t.Fatal(err)
	}
	if notes, _ := w.StartNotes(); notes["a"].First == nil || !notes["a"].First.Going || notes["a"].First.Text != "Read your brief." {
		t.Errorf("going: %+v", notes["a"].First)
	}
	if err := w.SettleStartFirst("a"); err != nil {
		t.Fatal(err)
	}
	if notes, _ := w.StartNotes(); len(notes) != 1 || notes["a"].First != nil {
		t.Errorf("settled: %+v", notes)
	}
	if data, _ := os.ReadFile(w.startJournalPath()); strings.Contains(string(data), "brief") {
		t.Errorf("the text is still on disk: %s", data)
	}
	if err := w.MarkStartFirst("gone"); err != nil {
		t.Errorf("a note that is gone: %v", err)
	}
}

func TestATakenNoteIsNoStartAnyMoreAndGoesWithItsText(t *testing.T) {
	w := Open(t.TempDir())
	for _, token := range []string{"a", "b"} {
		if err := w.PutStartNote(noteWithFirst(token)); err != nil {
			t.Fatal(err)
		}
		for want := range 2 {
			if n, took, err := w.TakeStartNote(token, token+"-2"); err != nil || took != (want == 0) || took && n.Session != token+"-2" {
				t.Fatalf("take %d: %+v %v %v", want, n, took, err)
			}
		}
	}
	if notes, err := w.StartNotes(); err != nil || len(notes) != 2 || notes["a"].First.Text != "Read your brief." {
		t.Fatalf("notes %+v, err %v", notes, err)
	}
	if err := errors.Join(w.DropStartNote("a"), w.DropOwedFirsts("p1", "b"), w.DropOwedFirsts("p1", "b-2")); err != nil {
		t.Fatal(err)
	}
	if w.HasStartJournal() {
		t.Error("the text is still on disk")
	}
}

func TestCheckingTheStartJournalChangesNothingAndLeavesNoFile(t *testing.T) {
	w := Open(t.TempDir())
	if err := w.CheckStartJournal(); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(w.home, StartJournalFile+".*")); len(left) != 1 || !strings.HasSuffix(left[0], ".lock") {
		t.Errorf("left %q", left)
	}
	if err := w.PutStartNote(noteWithFirst("a")); err != nil {
		t.Fatal(err)
	}
	if err := w.CheckStartJournal(); err != nil {
		t.Fatal(err)
	}
	if notes, err := w.StartNotes(); err != nil || len(notes) != 1 || len(w.TakeStartJournalsSetAside()) != 0 {
		t.Errorf("notes %+v, err %v", notes, err)
	}
}

func TestCheckingADamagedStartJournalSetsItAsideOnce(t *testing.T) {
	w := Open(t.TempDir())
	if err := os.WriteFile(w.startJournalPath(), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := w.CheckStartJournal(); err != nil {
		t.Fatal(err)
	}
	aside := w.TakeStartJournalsSetAside()
	if len(aside) != 1 || len(w.TakeStartJournalsSetAside()) != 0 {
		t.Fatalf("aside %q", aside)
	}
	if data, err := os.ReadFile(aside[0]); err != nil || string(data) != "{half" {
		t.Errorf("%q %v", data, err)
	}
	if err := w.PutStartNote(noteWithFirst("a")); err != nil {
		t.Errorf("the next note: %v", err)
	}
}

func TestCheckingAStartJournalThatCantBeReplacedSaysSo(t *testing.T) {
	w := Open(t.TempDir())
	if err := os.MkdirAll(w.startJournalPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := w.CheckStartJournal(); err == nil {
		t.Error("a journal that is a folder passed")
	}
}
