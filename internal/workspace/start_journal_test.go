package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func intent(node, token string) StartIntent {
	return StartIntent{Token: token, Project: "p1", Node: node, Name: "keen", Conv: "conv-1", Dir: "/tmp/x", Session: "keen",
		Writer: 4242, Server: "srv", At: time.Unix(1700000000, 0).UTC(), WasPID: 100, WasStart: "S1", WasPane: "%1"}
}

func TestStartIntentsArePutReplacedAndDroppedByTheirOwnToken(t *testing.T) {
	w := Open(t.TempDir())
	if w.HasStartJournal() {
		t.Fatal("a new home has a start journal")
	}
	if err := w.PutStartIntent(intent("1.1", "aa")); err != nil {
		t.Fatal(err)
	}
	if err := w.PutStartIntent(intent("1.2", "bb")); err != nil {
		t.Fatal(err)
	}
	if err := w.PutStartIntent(intent("1.1", "cc")); err != nil {
		t.Fatal(err)
	}
	all, err := w.StartJournal()
	if err != nil || len(all) != 2 || all[StartIntentKey("p1", "1.1")].Token != "cc" {
		t.Fatalf("journal %+v err %v", all, err)
	}
	if got := all[StartIntentKey("p1", "1.2")]; got != intent("1.2", "bb") {
		t.Errorf("read back %+v", got)
	}
	if err := w.DropStartIntent("p1", "1.1", "aa"); err != nil {
		t.Fatal(err)
	}
	if all, _ := w.StartJournal(); all[StartIntentKey("p1", "1.1")].Token != "cc" {
		t.Error("an old token dropped the newer entry")
	}
	_ = w.DropStartIntent("p1", "1.1", "cc")
	_ = w.DropStartIntent("p1", "1.2", "bb")
	if w.HasStartJournal() {
		t.Error("the empty journal was left on disk")
	}
}

func TestADamagedStartJournalIsNeverOverwrittenNorReadAsEmpty(t *testing.T) {
	w := Open(t.TempDir())
	path := filepath.Join(w.Home(), StartJournalFile)
	damaged := []byte("{\"starts\": {\"p1/1.1\": {\"token\": ")
	if err := os.WriteFile(path, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	if all, err := w.StartJournal(); err == nil || all != nil {
		t.Errorf("a damaged journal read as %v, err %v", all, err)
	}
	if err := w.PutStartIntent(intent("1.2", "bb")); err == nil {
		t.Error("a put on a damaged journal worked")
	}
	if err := w.DropStartIntent("p1", "1.1", "aa"); err == nil {
		t.Error("a drop on a damaged journal worked")
	}
	if got, _ := os.ReadFile(path); string(got) != string(damaged) {
		t.Errorf("the damaged journal was changed to %q", got)
	}
}

func TestAStartJournalHeldElsewhereIsNotWritten(t *testing.T) {
	w := Open(t.TempDir())
	lock, err := flockFor(filepath.Join(w.Home(), StartJournalFile)+".lock", 0, errStartJournalBusy)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if err := w.PutStartIntent(intent("1.1", "aa")); !errors.Is(err, errStartJournalBusy) {
		t.Errorf("put while held: %v", err)
	}
	if w.HasStartJournal() {
		t.Error("written while held")
	}
}

func TestAStartJournalThatCantBeWrittenSaysSo(t *testing.T) {
	if os.Geteuid() == 0 {
		return
	}
	home := t.TempDir()
	w := Open(home)
	if err := w.PutStartIntent(intent("1.1", "aa")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o700) })
	if err := w.PutStartIntent(intent("1.2", "bb")); err == nil {
		t.Error("a put in a home that can't be written worked")
	}
	if all, err := w.StartJournal(); err != nil || len(all) != 1 {
		t.Errorf("the journal after a failed put: %v %v", all, err)
	}
}
