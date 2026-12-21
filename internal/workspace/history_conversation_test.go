package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHistoryKeepsTheConversationAndReadsOldLines(t *testing.T) {
	w := Open(t.TempDir())
	ended := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	day := ended.Format(DayLayout)
	dir := filepath.Join(w.Home(), "history")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"name":"tester","ended":"2026-12-12T09:00:00Z","files":0,"how":"finished"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, day+".jsonl"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := w.AppendHistory(HistoryRecord{Name: "tester", Conversation: "c-2\nx", Ended: ended, HowItEnded: EndedVanished}); err != nil {
		t.Fatal(err)
	}
	recs, err := w.ReadHistory(day)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("records = %+v, want the old line and the new one", recs)
	}
	if recs[0].Conversation != "c-2 x" || recs[0].HowItEnded != EndedVanished {
		t.Errorf("new record = %+v, want its conversation kept on one line", recs[0])
	}
	if recs[1].Conversation != "" || recs[1].Name != "tester" || recs[1].HowItEnded != EndedFinished {
		t.Errorf("old record = %+v, want it read with no conversation", recs[1])
	}
}
