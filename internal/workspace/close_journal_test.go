package workspace

import (
	"testing"
)

func TestCloseJournalKeepsOneEntryPerCloseAndGoesWhenEmpty(t *testing.T) {
	w := newWS(t)
	if w.HasCloseJournal() {
		t.Fatal("a new home has a close journal")
	}
	key := CloseKey("p1", "spec")
	if err := w.PutCloseJournal(key, CloseJournalEntry{Token: "a", Stage: CloseTyping, Offset: 12}); err != nil {
		t.Fatal(err)
	}
	if err := w.StageCloseJournal(key, "b", CloseStopping, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.StageCloseJournal(key, "a", CloseStarting, "new-id"); err != nil {
		t.Fatal(err)
	}
	all, err := w.CloseJournal()
	if e := all[key]; err != nil || e.Token != "a" || e.Stage != CloseStarting || e.NewID != "new-id" || e.Offset != 12 {
		t.Fatalf("entry %+v err %v", all[key], err)
	}
	if err := w.DropCloseJournal(key, "b"); err != nil || !w.HasCloseJournal() {
		t.Fatalf("another token dropped the entry: %v", err)
	}
	if err := w.DropCloseJournal(key, "a"); err != nil || w.HasCloseJournal() {
		t.Fatalf("the last entry's drop left the file: %v", err)
	}
	if err := w.StageCloseJournal(key, "a", CloseStopping, ""); err != nil || w.HasCloseJournal() {
		t.Fatalf("a stage after the drop wrote the entry back: %v", err)
	}
}
