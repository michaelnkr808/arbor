package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A session's context figure is saved at most every ContextEvery (judged
// from its own file), each in its own private file, and old or surplus
// files go.
func TestContextFiguresSaveThrottlePruneAndCap(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	if got, err := w.ContextFigures(); err != nil || len(got) != 0 {
		t.Fatalf("no folder: %v %v", got, err)
	}
	if saved, err := w.SaveContextFigure("sess-a", 0.42, now); !saved || err != nil {
		t.Fatalf("first save: %v %v", saved, err)
	}
	if saved, _ := w.SaveContextFigure("sess-a", 0.9, now.Add(10*time.Second)); saved {
		t.Error("saved again within 30 seconds")
	}
	if got, _ := w.ContextFigures(); got["sess-a"].Used != 0.42 {
		t.Errorf("figure %+v", got["sess-a"])
	}
	if saved, _ := w.SaveContextFigure("sess-a", 1.5, now.Add(31*time.Second)); !saved {
		t.Error("not saved after 30 seconds")
	}
	if got, _ := w.ContextFigures(); got["sess-a"].Used != 1 {
		t.Errorf("figure %+v", got["sess-a"])
	}
	path := filepath.Join(w.Home(), ContextDir, "sess-a.json")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v %v", info, err)
	}
	// A file not written for a day goes on the next save.
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := w.SaveContextFigure("sess-b", 0.5, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, _ := w.ContextFigures()
	if _, kept := got["sess-a"]; kept || got["sess-b"].Used != 0.5 {
		t.Errorf("after a day: %+v", got)
	}
	// The count is capped, the newest kept.
	for i := range ContextMax + 20 {
		p := filepath.Join(w.Home(), ContextDir, fmt.Sprintf("s-%d.json", i))
		if _, err := w.SaveContextFigure(fmt.Sprintf("s-%d", i), 0.1, now); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-time.Hour + time.Duration(i)*time.Second)
		_ = os.Chtimes(p, at, at)
	}
	if _, err := w.SaveContextFigure("last", 0.1, now); err != nil {
		t.Fatal(err)
	}
	got, _ = w.ContextFigures()
	if len(got) != ContextMax {
		t.Errorf("%d figures, want %d", len(got), ContextMax)
	}
	if _, kept := got["last"]; !kept {
		t.Error("the newest was dropped")
	}
	if _, kept := got["s-0"]; kept {
		t.Error("the oldest was kept")
	}
	for _, id := range []string{"", "../x", "a/b", "a b"} {
		if _, err := w.SaveContextFigure(id, 0.5, now); err == nil {
			t.Errorf("%q saved", id)
		}
	}
}

// The day's nudge is claimed (recorded) before typing; a failed typing gets
// one retry after the wait; never two typed nudges in a day.
func TestLeadNudgeClaimsAndRecords(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	key := LeadNudgeKey("p1", "boss")
	day, retry := 24*time.Hour, 2*time.Minute
	if ok, err := w.ClaimLeadNudge(key, now, day, retry); !ok || err != nil {
		t.Fatalf("first claim: %v %v", ok, err)
	}
	// The claim is the day's record: typed or not, no second claim...
	if ok, _ := w.ClaimLeadNudge(key, now.Add(5*time.Minute), day, retry); ok {
		t.Error("a second claim with no failure recorded")
	}
	// ... unless the typing failed: one retry, after the wait.
	if err := w.FailLeadNudge(key, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := w.ClaimLeadNudge(key, now.Add(2*time.Minute), day, retry); ok {
		t.Error("a retry before the wait")
	}
	if ok, _ := w.ClaimLeadNudge(key, now.Add(4*time.Minute), day, retry); !ok {
		t.Error("no retry after the wait")
	}
	if err := w.FailLeadNudge(key, now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ok, _ := w.ClaimLeadNudge(key, now.Add(10*time.Minute), day, retry); ok {
		t.Error("a second retry the same day")
	}
	// Typed: never another that day.
	w2 := Open(t.TempDir())
	if ok, _ := w2.ClaimLeadNudge(key, now, day, retry); !ok {
		t.Fatal("claim")
	}
	brief := now.Add(-72 * time.Hour)
	if err := w2.RecordLeadNudge(key, now.Add(time.Second), brief); err != nil {
		t.Fatal(err)
	}
	_ = w2.FailLeadNudge(key, now.Add(time.Minute)) // a late failure report changes nothing
	if ok, _ := w2.ClaimLeadNudge(key, now.Add(5*time.Hour), day, retry); ok {
		t.Error("a second nudge the same day")
	}
	if ok, _ := w2.ClaimLeadNudge(key, now.Add(25*time.Hour), day, retry); !ok {
		t.Error("no nudge the next day")
	}
	all, _ := w2.LeadNudges()
	if n := all[key]; !n.BriefMod.Equal(brief) || !n.At.Equal(now.Add(time.Second)) {
		t.Errorf("record %+v", n)
	}
	// A name with a dot is the same key as its tmux session name.
	if LeadNudgeKey("p1", "a.b") != LeadNudgeKey("p1", "a-b") {
		t.Error("keys differ")
	}
}

// A close claim holds an agent for one window; another is refused; it
// expires, the holder renews it, and only its holder gives it back.
func TestCloseClaims(t *testing.T) {
	w := Open(t.TempDir())
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	key := CloseKey("p1", "boss")
	a := CloseClaim{Token: "a", Session: "boss", Pane: "%1", Until: now.Add(time.Hour)}
	if err := w.ClaimClose(key, a, now); err != nil {
		t.Fatal(err)
	}
	if err := w.ClaimClose(key, CloseClaim{Token: "b", Until: now.Add(time.Hour)}, now); err != ErrCloseClaimed {
		t.Errorf("second window: %v", err)
	}
	if !w.ClosingAgent("boss", "", now) || !w.ClosingAgent("", "%1", now) || w.ClosingAgent("other", "%2", now) {
		t.Error("ClosingAgent")
	}
	// The holder renews it.
	if err := w.ClaimClose(key, CloseClaim{Token: "a", Session: "boss", Pane: "%1", Until: now.Add(3 * time.Hour)}, now); err != nil {
		t.Fatalf("renew: %v", err)
	}
	if !w.ClosingAgent("boss", "", now.Add(2*time.Hour)) {
		t.Error("the renewed claim did not hold")
	}
	if err := w.ClaimClose(key, a, now); err != nil { // back to an hour
		t.Fatal(err)
	}
	_ = w.ReleaseClose(key, "b", now)
	if !w.ClosingAgent("boss", "", now) {
		t.Error("another token released it")
	}
	if w.ClosingAgent("boss", "", now.Add(2*time.Hour)) {
		t.Error("an expired claim still holds")
	}
	_ = w.ReleaseClose(key, "a", now)
	if w.ClosingAgent("boss", "", now) {
		t.Error("not released")
	}
	if err := w.ClaimClose(key, CloseClaim{Token: "b", Until: now.Add(time.Hour)}, now); err != nil {
		t.Errorf("after the release: %v", err)
	}
}

// A claim an older Arbor window wrote for :refresh (the same file, the same
// shape, keyed by project and plain name) still holds the agent.
func TestCloseClaimsReadTheRefreshFile(t *testing.T) {
	home := t.TempDir()
	w := Open(home)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	old := `{"claims":{"p1/boss":{"token":"old-window","session":"boss","pane":"%3","until":"2026-11-26T13:00:00Z"}}}`
	if err := os.WriteFile(filepath.Join(home, "refresh-claims.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if !w.ClosingAgent("boss", "", now) || !w.ClosingAgent("", "%3", now) {
		t.Error("an old :refresh claim does not hold the agent")
	}
	if err := w.ClaimClose(CloseKey("p1", "boss"), CloseClaim{Token: "new", Until: now.Add(time.Hour)}, now); err != ErrCloseClaimed {
		t.Errorf("claiming over an old :refresh claim: %v", err)
	}
}
