package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAppendHistoryOnceWritesWhenTheDayCannotBeRead(t *testing.T) {
	w := Open(t.TempDir())
	started := time.Now().Add(-time.Hour).Round(0)
	end := HistoryRecord{Name: "duo", Started: started, Ended: time.Now().Round(0), HowItEnded: EndedVanished}
	if err := w.AppendHistory(HistoryRecord{Name: "earlier", Ended: end.Ended}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(w.historyDir(), end.Ended.Format(DayLayout)+".jsonl")
	if err := os.Chmod(path, 0o200); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o600) })
	if f, err := os.Open(path); err == nil {
		f.Close()
		t.Skip("the day file is still readable here")
	}
	if ok, err := w.AppendHistoryOnce(end, time.Time{}); err != nil || !ok {
		t.Fatalf("an end was dropped because the day could not be read: written %v, %v", ok, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	recs, err := w.ReadHistory(end.Ended.Format(DayLayout))
	if err != nil || len(recs) != 2 {
		t.Fatalf("lines = %+v, %v; want the earlier one and the end", recs, err)
	}
}
