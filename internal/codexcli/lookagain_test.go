package codexcli

import (
	"os"
	"testing"
	"time"
)

func TestAMissingConversationFileIsLookedForAgain(t *testing.T) {
	home := t.TempDir()
	meta := `"cwd":"/w/proj","originator":"codex-tui","source":"cli","timestamp":"2026-12-13T16:49:31Z"`
	today := time.Date(2026, 12, 13, 16, 49, 31, 0, time.UTC)
	id, now := v7ID(today, 70), time.Now()
	at := now.Add(-2 * time.Minute)
	if _, ok := threadOf(home, id, at, now); ok {
		t.Fatal("found a file that is not there")
	}
	path := dayFile(t, home, today, id, meta)
	if _, ok := threadOf(home, id, at, now.Add(2*time.Minute)); !ok {
		t.Error("a file that came back is not found by a later poll")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := threadOf(home, id, at, now.Add(3*time.Minute)); ok {
		t.Fatal("a removed file still counts")
	}
	dayFile(t, home, today, id, meta)
	if !Kept(home, id, "/w/proj") {
		t.Error("a file that came back is not found when w asks")
	}
}
