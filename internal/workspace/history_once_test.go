package workspace

import (
	"testing"
	"time"
)

func TestAppendHistoryOnceSkipsALineAnotherWindowWrote(t *testing.T) {
	home := t.TempDir()
	a, b := Open(home), Open(home)
	started := time.Date(2026, 3, 11, 11, 0, 0, 0, time.Local)
	seen := started.Add(time.Minute)
	end := HistoryRecord{Name: "duo", Conversation: "c1", Started: started, Ended: started.Add(time.Hour), HowItEnded: EndedFinished}
	if ok, err := a.AppendHistoryOnce(end, seen); err != nil || !ok {
		t.Fatalf("first window: written %v, %v", ok, err)
	}
	later := end
	later.Ended = end.Ended.Add(2 * time.Second)
	if ok, err := b.AppendHistoryOnce(later, seen.Add(time.Second)); err != nil || ok {
		t.Fatalf("second window wrote the same end again: written %v, %v", ok, err)
	}
	again := end
	again.Ended = end.Ended.Add(time.Minute)
	if ok, err := b.AppendHistoryOnce(again, end.Ended.Add(30*time.Second)); err != nil || !ok {
		t.Fatalf("an end after the agent worked again was skipped: written %v, %v", ok, err)
	}
	other := end
	other.Started, other.Conversation = started.Add(time.Minute), "c2"
	if ok, err := a.AppendHistoryOnce(other, time.Time{}); err != nil || !ok {
		t.Fatalf("a new run under the same name was skipped: written %v, %v", ok, err)
	}
	recs, err := a.ReadHistory(end.Ended.Format(DayLayout))
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 {
		t.Fatalf("lines = %d, want 3: %+v", len(recs), recs)
	}
}
