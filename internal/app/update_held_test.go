package app

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestUpdateDoesNotBlameTheNetworkForALock(t *testing.T) {
	e := newUpdateEnv(t, 120)
	f, err := os.Create(filepath.Join(e.src.Home, "update.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	feed(e.m, e.m.updateCommand())
	if want := "Another Arbor is looking for a new version or updating right now: try again in a moment"; e.m.notice != want {
		t.Errorf("notice %q, want %q", e.m.notice, want)
	}
}
