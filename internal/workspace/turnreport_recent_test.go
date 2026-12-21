package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func recentIDs(rs []TurnReport) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.Thread)
	}
	return out
}

func recentReport(t *testing.T) (*Workspace, string, string) {
	t.Helper()
	w := Open(t.TempDir())
	name, key, err := NewTurnReport()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.OpenTurnReport(name, key); err != nil {
		t.Fatal(err)
	}
	return w, name, key
}

func TestAReportKeepsTheLastFewConversationsNewestFirst(t *testing.T) {
	w, name, key := recentReport(t)
	if got := w.TurnReportsOf(name); len(got) != 0 {
		t.Fatalf("before any turn: %v", got)
	}
	at := time.Date(2026, 12, 13, 16, 0, 0, 0, time.UTC)
	for i, id := range []string{"main-a", "title-a", "main-a", "sub-1"} {
		if err := w.SaveTurnReport(name, key, id, at.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	got := w.TurnReportsOf(name)
	if ids := recentIDs(got); fmt.Sprint(ids) != "[sub-1 main-a title-a]" {
		t.Fatalf("kept %v", ids)
	}
	if !got[1].At.Equal(at.Add(2 * time.Second)) {
		t.Errorf("main-a's time is its latest report's: %v", got[1].At)
	}
	if id, _, ok := w.TurnReportOf(name); !ok || id != "sub-1" {
		t.Errorf("TurnReportOf %q %v", id, ok)
	}
	for i := range MaxTurnReports + 3 {
		if err := w.SaveTurnReport(name, key, fmt.Sprintf("t-%d", i), at.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if ids := recentIDs(w.TurnReportsOf(name)); len(ids) != MaxTurnReports || ids[0] != fmt.Sprintf("t-%d", MaxTurnReports+2) {
		t.Errorf("bounded list %v", ids)
	}
}

func TestAReportFileOfAnOlderArborGivesItsOneConversation(t *testing.T) {
	w, name, key := recentReport(t)
	path := filepath.Join(w.home, TurnReportDir, name+".json")
	old := `{"key":"` + turnReportHash(key) + `","thread":"old-1","at":"2026-12-01T10:00:00Z"}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if ids := recentIDs(w.TurnReportsOf(name)); fmt.Sprint(ids) != "[old-1]" {
		t.Fatalf("read %v", ids)
	}
	if err := w.SaveTurnReport(name, key, "new-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if ids := recentIDs(w.TurnReportsOf(name)); fmt.Sprint(ids) != "[new-1]" {
		t.Errorf("after a report %v", ids)
	}
}

func TestReportsKeptAtTheSameMomentAllStay(t *testing.T) {
	w, name, key := recentReport(t)
	var wg sync.WaitGroup
	for i := range MaxTurnReports {
		wg.Add(1)
		go func() {
			defer wg.Done()
			other := Open(w.home)
			if err := other.SaveTurnReport(name, key, fmt.Sprintf("c-%d", i), time.Now()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := w.TurnReportsOf(name); len(got) != MaxTurnReports {
		t.Errorf("kept %v of %d", recentIDs(got), MaxTurnReports)
	}
}
