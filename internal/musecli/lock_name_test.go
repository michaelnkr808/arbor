package musecli

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestALockOfAnEndedMuseCodeUnderAnotherNameRefusesOnlyOnADiskOthersCanUse(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now := time.Now()
	session(t, data, now, idA, work, lockOf(999999, "far"))
	session(t, data, now, idB, work, lockOf(999999, "mac"))
	session(t, data, now, idC, work, "")
	was := onSharedDisk
	t.Cleanup(func() { onSharedDisk = was })
	for _, shared := range []bool{false, true} {
		onSharedDisk = func(string) bool { return shared }
		why := Refusal(data, idA, work, 0, "mac")
		if shared != strings.Contains(why, "may be open on another computer: its lock names \"far\"") || shared == (why == "") {
			t.Errorf("shared %v: %q", shared, why)
		}
		for name, why := range map[string]string{
			"its own process": Refusal(data, idA, work, 999999, "mac"),
			"the same name":   Refusal(data, idB, work, 0, "mac"),
			"a lock let go":   Refusal(data, idC, work, 0, "mac"),
		} {
			if why != "" {
				t.Errorf("shared %v, %s: %q", shared, name, why)
			}
		}
	}
}

func TestASessionARunningMuseCodeHereHasOpenIsNotOpenedAgainUnderAnyName(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now, pid := time.Now(), os.Getpid()
	session(t, data, now, idA, work, lockOf(pid, "older"))
	session(t, data, now, idB, work, lockOf(pid, "newer"))
	was := procOf
	t.Cleanup(func() { procOf = was })
	for name, c := range map[string]struct {
		p    proc
		open bool
	}{
		"Muse Code that wrote the lock":         {proc{"muse", now.Add(-time.Hour)}, true},
		"Muse Code that started after the lock": {proc{"muse", now.Add(time.Hour)}, false},
		"another program":                       {proc{"/bin/zsh", now.Add(-time.Hour)}, false},
	} {
		procOf = func(int) (proc, bool) { return c.p, true }
		for id, host := range map[string]string{idA: "newer", idB: "older"} {
			if why := Refusal(data, id, work, 0, host); c.open != strings.Contains(why, "open in another Muse Code right now") {
				t.Errorf("%s, looked at as %s: %q", name, host, why)
			}
		}
	}
}

func TestAFolderOfThisComputersOwnDiskIsNotShared(t *testing.T) {
	if onSharedDisk(t.TempDir()) {
		t.Error("the test's own folder counts as shared")
	}
	if !onSharedDisk(t.TempDir() + "/gone") {
		t.Error("a folder that can't be asked about counts as not shared")
	}
}

func TestASessionIsLearnedUnderAnotherNameOnlyFromAMuseCodeRunningHere(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now, pid := time.Now(), os.Getpid()
	session(t, data, now, idA, work, lockOf(pid, "far"))
	since := now.Add(-time.Hour)
	was := procOf
	t.Cleanup(func() { procOf = was })
	for name, c := range map[string]struct {
		p    proc
		want string
	}{
		"it wrote the lock":         {proc{"muse", since}, idA},
		"it started after the lock": {proc{"muse", now.Add(time.Hour)}, ""},
		"it is another program":     {proc{"/bin/zsh", since}, ""},
	} {
		procOf = func(int) (proc, bool) { return c.p, true }
		if got := Learned(data, work, since, nil, pid, "mac"); got != c.want {
			t.Errorf("%s: learned %q, want %q", name, got, c.want)
		}
	}
	session(t, data, now, idB, work, lockOf(pid, "mac"))
	procOf = func(int) (proc, bool) { return proc{"muse", since}, true }
	if got := Learned(data, work, since, nil, pid, "mac"); got != "" {
		t.Errorf("two sessions of one process: learned %q", got)
	}
}
