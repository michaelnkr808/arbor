package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func historyWorkspace(t *testing.T, now time.Time) *Workspace {
	t.Helper()
	w := Open(filepath.Join(t.TempDir(), "home"))
	w.SetClock(func() time.Time { return now })
	return w
}

func TestHistoryRoundTripKeepsEveryField(t *testing.T) {
	day := time.Date(2026, 11, 9, 14, 0, 0, 0, time.UTC)
	w := historyWorkspace(t, day)
	rec := HistoryRecord{
		Name: "build", ProjectID: "p1", Project: "Arbor", Runtime: "claude",
		Started: day.Add(-30 * time.Minute), Ended: day, Branch: "worktree-x", Files: 3,
		Verdict: "Two problems found", HowItEnded: EndedFinished,
	}
	if err := w.AppendHistory(rec); err != nil {
		t.Fatal(err)
	}
	got, err := w.ReadHistory("2026-11-09")
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	if !got[0].Started.Equal(rec.Started) || !got[0].Ended.Equal(rec.Ended) {
		t.Errorf("times changed: %+v", got[0])
	}
	got[0].Started, got[0].Ended, rec.Started, rec.Ended = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	if got[0] != rec {
		t.Errorf("got %+v, want %+v", got[0], rec)
	}
}

func TestHistoryFileModesAndOneLine(t *testing.T) {
	now := time.Date(2026, 11, 9, 14, 0, 0, 0, time.UTC)
	w := historyWorkspace(t, now)
	if err := w.AppendHistory(HistoryRecord{Name: "a\nb", Ended: now, HowItEnded: EndedStopped}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(w.home, "history", "2026-11-09.jsonl")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v, want 0600", info.Mode().Perm())
	}
	dir, _ := os.Stat(filepath.Dir(path))
	if dir.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v, want 0700", dir.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	if strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), `"a b"`) {
		t.Errorf("file = %q, want one line with the name on one line", data)
	}
}

func TestReadHistoryNewestFirstAndSkipsBadLines(t *testing.T) {
	now := time.Date(2026, 11, 9, 14, 0, 0, 0, time.UTC)
	w := historyWorkspace(t, now)
	for i, name := range []string{"first", "second", "third"} {
		if err := w.AppendHistory(HistoryRecord{Name: name, Ended: now.Add(time.Duration(i) * time.Minute), HowItEnded: EndedFinished}); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(w.home, "history", "2026-11-09.jsonl")
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString("this is not json\n{\"name\": \n\n")
	f.Close()
	got, err := w.ReadHistory("2026-11-09")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range got {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "third,second,first" {
		t.Errorf("names = %v, want newest first with the bad lines skipped", names)
	}
}

func TestReadHistoryOtherDayAndBadDay(t *testing.T) {
	now := time.Date(2026, 11, 9, 14, 0, 0, 0, time.UTC)
	w := historyWorkspace(t, now)
	if err := w.AppendHistory(HistoryRecord{Name: "x", Ended: now}); err != nil {
		t.Fatal(err)
	}
	if got, err := w.ReadHistory("2026-11-08"); err != nil || len(got) != 0 {
		t.Errorf("yesterday = %v, %v; want nothing", got, err)
	}
	if _, err := w.ReadHistory("../x"); err == nil {
		t.Error("a bad day was accepted")
	}
}

func TestAppendHistoryFilesByEndedDay(t *testing.T) {
	now := time.Date(2026, 11, 10, 0, 0, 5, 0, time.UTC)
	w := historyWorkspace(t, now)
	ended := time.Date(2026, 11, 9, 23, 59, 59, 0, time.UTC)
	if err := w.AppendHistory(HistoryRecord{Name: "late", Ended: ended}); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.ReadHistory("2026-11-09"); len(got) != 1 {
		t.Errorf("the record is not in the day it ended: %v", got)
	}
	if got, _ := w.ReadHistory("2026-11-10"); len(got) != 0 {
		t.Errorf("the record leaked into the next day: %v", got)
	}
}

func TestReadHistoryIsBounded(t *testing.T) {
	now := time.Date(2026, 11, 9, 14, 0, 0, 0, time.UTC)
	w := historyWorkspace(t, now)
	for i := 0; i < maxHistoryRecords+5; i++ {
		if err := w.AppendHistory(HistoryRecord{Name: "a", Ended: now.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(w.home, "history", "2026-11-09.jsonl")
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(strings.Repeat("x", maxHistoryLine+10) + "\n")
	f.Close()
	got, err := w.ReadHistory("2026-11-09")
	if err != nil || len(got) != maxHistoryRecords {
		t.Fatalf("got %d records, err %v; want %d", len(got), err, maxHistoryRecords)
	}
	if !got[0].Ended.Equal(now.Add(time.Duration(maxHistoryRecords+4) * time.Second)) {
		t.Errorf("newest = %v", got[0].Ended)
	}
}
