package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const reportedThread = "0199a2b3-c4d5-7e6f-8a9b-0c1d2e3f4a5b"

func openedReport(t *testing.T) (*Workspace, string, string) {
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

func TestATurnReportKeepsTheLatestConversationForItsOwnSecret(t *testing.T) {
	w, name, key := openedReport(t)
	if _, _, ok := w.TurnReportOf(name); ok {
		t.Error("a report before any turn")
	}
	at := time.Date(2026, 12, 13, 9, 0, 0, 0, time.FixedZone("x", 3600))
	if err := w.SaveTurnReport(name, key, reportedThread, at); err != nil {
		t.Fatal(err)
	}
	if id, when, ok := w.TurnReportOf(name); !ok || id != reportedThread || !when.Equal(at) {
		t.Errorf("report %q %v %v", id, when, ok)
	}
	const after = "0199a2b3-c4d5-7e6f-8a9b-0c1d2e3f4a5c"
	if err := w.SaveTurnReport(name, key, after, at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if id, _, _ := w.TurnReportOf(name); id != after {
		t.Errorf("after a new conversation: %q", id)
	}
	info, err := os.Stat(filepath.Join(w.Home(), TurnReportDir, name+".json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("file %v %v", info, err)
	}
	dir, err := os.Stat(filepath.Join(w.Home(), TurnReportDir))
	if err != nil || dir.Mode().Perm() != 0o700 {
		t.Errorf("folder %v %v", dir, err)
	}
	b, _ := os.ReadFile(filepath.Join(w.Home(), TurnReportDir, name+".json"))
	if string(b) == "" || strings.Contains(string(b), key) {
		t.Errorf("the file holds the secret itself: %s", b)
	}
}

func TestATurnReportIsRefusedWithoutItsSecretOrItsFile(t *testing.T) {
	w, name, key := openedReport(t)
	other, otherKey, _ := NewTurnReport()
	now := time.Now()
	for what, err := range map[string]error{
		"the wrong secret": w.SaveTurnReport(name, otherKey, reportedThread, now),
		"no file":          w.SaveTurnReport(other, otherKey, reportedThread, now),
		"a name of a path": w.SaveTurnReport("../"+name[3:], key, reportedThread, now),
		"an id of a path":  w.SaveTurnReport(name, key, "../x", now),
		"an empty id":      w.SaveTurnReport(name, key, "", now),
		"a short secret":   w.SaveTurnReport(name, key[:10], reportedThread, now),
	} {
		if err != ErrTurnReportRefused {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, _, ok := w.TurnReportOf(name); ok {
		t.Error("a refused report was kept")
	}
	if _, err := os.Stat(filepath.Join(w.Home(), TurnReportDir, other+".json")); !os.IsNotExist(err) {
		t.Errorf("a report with no file made one: %v", err)
	}
}

func TestADroppedTurnReportTakesNoMore(t *testing.T) {
	w, name, key := openedReport(t)
	w.DropTurnReport(name)
	if err := w.SaveTurnReport(name, key, reportedThread, time.Now()); err != ErrTurnReportRefused {
		t.Errorf("after the drop: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(w.Home(), TurnReportDir))
	if len(entries) != 0 {
		t.Errorf("%d files left", len(entries))
	}
}

func TestReportFilesNoRecordUsesArePrunedOnceOld(t *testing.T) {
	w, used, _ := openedReport(t)
	young, youngKey, _ := NewTurnReport()
	if err := w.OpenTurnReport(young, youngKey); err != nil {
		t.Fatal(err)
	}
	old, oldKey, _ := NewTurnReport()
	if err := w.OpenTurnReport(old, oldKey); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(w.Home(), TurnReportDir)
	long := time.Now().Add(-2 * time.Hour)
	for _, name := range []string{used, old} {
		if err := os.Chtimes(filepath.Join(dir, name+".json"), long, long); err != nil {
			t.Fatal(err)
		}
	}
	other := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := w.PruneTurnReports(map[string]bool{used: true}, time.Now().Add(-time.Hour)); got != 1 {
		t.Errorf("removed %d", got)
	}
	for name, want := range map[string]bool{used: true, young: true, old: false} {
		if _, err := os.Stat(filepath.Join(dir, name+".json")); (err == nil) != want {
			t.Errorf("%s kept %v, want %v", name, err == nil, want)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("a file of another shape was removed: %v", err)
	}
}
