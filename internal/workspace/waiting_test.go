package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWaitingNoteRoundTripAndFreshness(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	if _, ok := ReadWaiting(home, now); ok {
		t.Fatal("a missing note counted as fresh")
	}
	if err := WriteWaiting(home, Waiting{WrittenAt: now, Need: 3, Working: 1}); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(home, WaitingFile))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	w, ok := ReadWaiting(home, now.Add(5*time.Second))
	if !ok || w.Need != 3 || w.Working != 1 {
		t.Errorf("got %+v %v", w, ok)
	}
	if _, ok := ReadWaiting(home, now.Add(time.Minute)); ok {
		t.Error("an old note counted as fresh")
	}
	if err := ClearWaiting(home); err != nil {
		t.Fatal(err)
	}
	if err := ClearWaiting(home); err != nil {
		t.Errorf("clearing a missing note: %v", err)
	}
	os.WriteFile(filepath.Join(home, WaitingFile), []byte("not json"), 0o600)
	if _, ok := ReadWaiting(home, now); ok {
		t.Error("a damaged note counted as fresh")
	}
}

func TestNextRequestIsTakenOnceAndOldOnesAreDropped(t *testing.T) {
	home := t.TempDir()
	now := time.Now()
	if TakeNextRequest(home, now) {
		t.Fatal("took a request that is not there")
	}
	if err := RequestNext(home, now); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(home, NextRequestFile))
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	if !TakeNextRequest(home, now) || TakeNextRequest(home, now) {
		t.Error("a request must be taken exactly once")
	}
	_ = RequestNext(home, now.Add(-time.Minute))
	if TakeNextRequest(home, now) {
		t.Error("an old request was acted on")
	}
}
