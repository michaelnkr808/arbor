package musecli

import (
	"os"
	"strings"
	"testing"
	"time"
)

func museRunning(t *testing.T, start time.Time) {
	t.Helper()
	was := procOf
	t.Cleanup(func() { procOf = was })
	procOf = func(int) (proc, bool) { return proc{name: "/opt/homebrew/bin/muse", start: start}, true }
}

func TestALockWhosePidNowBelongsToAnotherProcessDoesNotRefuseAResume(t *testing.T) {
	data, work := t.TempDir(), t.TempDir()
	now := time.Now()
	dir := session(t, data, now, idB, work, lockOf(os.Getpid(), "mac"))
	written := now.Add(-2 * time.Hour)
	if err := os.Chtimes(dir+"/.session.lock", written, written); err != nil {
		t.Fatal(err)
	}
	if why := Refusal(data, idB, work, 0, "mac"); why != "" {
		t.Errorf("the pid is this test's own process, not Muse Code: %q", why)
	}
	was := procOf
	t.Cleanup(func() { procOf = was })
	for name, c := range map[string]struct {
		p      proc
		ok     bool
		refuse bool
	}{
		"muse that wrote the lock":        {proc{"/opt/homebrew/bin/muse", written.Add(-time.Minute)}, true, true},
		"muse started after the lock":     {proc{"muse", written.Add(time.Hour)}, true, false},
		"another program on the same pid": {proc{"/usr/bin/sleep", written.Add(-time.Minute)}, true, false},
		"a process ps could not describe": {proc{}, false, true},
	} {
		procOf = func(int) (proc, bool) { return c.p, c.ok }
		why := Refusal(data, idB, work, 0, "mac")
		if got := strings.Contains(why, "open in another Muse Code right now"); got != c.refuse {
			t.Errorf("%s: %q", name, why)
		}
	}
}

func TestPsDescribesAProcessByItsNameAndStartTime(t *testing.T) {
	p, ok := procOf(os.Getpid())
	if !ok || !strings.Contains(p.name, "musecli") || p.start.After(time.Now()) || p.start.Before(time.Now().Add(-time.Hour)) {
		t.Errorf("this process reads %+v %v", p, ok)
	}
	if p, ok := readProc("Thu Dec  7 18:45:54 2026 /opt/homebrew/bin/muse\n"); !ok || p.name != "/opt/homebrew/bin/muse" || p.start != time.Date(2026, 12, 7, 18, 45, 54, 0, time.UTC) {
		t.Errorf("read %+v %v", p, ok)
	}
}
