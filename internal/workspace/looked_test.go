package workspace

import (
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestLookedIsSharedByTwoWindowsAndKeepsTheNewest(t *testing.T) {
	home := t.TempDir()
	a, b := Open(home), Open(home)
	at := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			if err := a.StampLooked([]string{"pa", "shared"}, at.Add(time.Duration(i)*time.Second)); err != nil {
				t.Error(err)
			}
		}(i)
		go func(i int) {
			defer wg.Done()
			if err := b.StampLooked([]string{"pb-" + strconv.Itoa(i), "shared"}, at.Add(time.Duration(i)*time.Minute)); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	got, err := Open(home).ReadLooked()
	if err != nil {
		t.Fatal(err)
	}
	if !got["pa"].Equal(at.Add(19*time.Second)) || !got["shared"].Equal(at.Add(19*time.Minute)) {
		t.Errorf("pa %v shared %v", got["pa"], got["shared"])
	}
	for i := 0; i < 20; i++ {
		if _, ok := got["pb-"+strconv.Itoa(i)]; !ok {
			t.Errorf("window b's stamp %d was lost", i)
		}
	}
	if err := a.StampLooked([]string{"shared"}, at); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.ReadLooked(); !got["shared"].Equal(at.Add(19 * time.Minute)) {
		t.Errorf("an older stamp moved the look back to %v", got["shared"])
	}
	info, err := os.Stat(a.lookedPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("looked.json: %v %v", info, err)
	}
}

func TestLookedMissingOrDamaged(t *testing.T) {
	w := Open(t.TempDir())
	got, err := w.ReadLooked()
	if err != nil || len(got) != 0 {
		t.Fatalf("missing file: %v %v", got, err)
	}
	if err := os.WriteFile(w.lookedPath(), []byte("{\"projects\": [1, 2"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := w.ReadLooked(); err == nil || len(got) != 0 {
		t.Fatalf("damaged file: %v %v", got, err)
	}
	at := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	if err := w.StampLooked([]string{"p1", "", "bad\nid"}, at); err != nil {
		t.Fatal(err)
	}
	got, err = w.ReadLooked()
	if err != nil || len(got) != 1 || !got["p1"].Equal(at) {
		t.Errorf("after a stamp over a damaged file: %v %v", got, err)
	}
	if err := w.StampLooked([]string{"p1"}, time.Time{}); err == nil {
		t.Error("a zero time was stamped")
	}
}

func TestHistoryDaysFromListsOnlyDaysFromTheLook(t *testing.T) {
	w := Open(t.TempDir())
	if days, err := w.HistoryDaysFrom("2026-12-14"); err != nil || len(days) != 0 {
		t.Fatalf("no history folder: %v %v", days, err)
	}
	for _, d := range []string{"2026-12-10", "2026-12-14", "2026-12-16", "2026-12-15"} {
		end, _ := time.ParseInLocation(DayLayout, d, time.Local)
		if err := w.AppendHistory(HistoryRecord{Name: "x", Ended: end.Add(time.Hour), HowItEnded: EndedFinished}); err != nil {
			t.Fatal(err)
		}
	}
	days, err := w.HistoryDaysFrom("2026-12-14")
	if err != nil || len(days) != 3 || days[0] != "2026-12-14" || days[2] != "2026-12-16" {
		t.Errorf("days %v %v", days, err)
	}
}
