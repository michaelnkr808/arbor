package app

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/selfupdate"
)

func TestTheSecondWindowsUpdateDoesNotSayTheOldArborStays(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.tick()
	e.wait()
	first := selfupdate.New(selfupdate.Detect("0.1.0", selfupdate.Mark, "0.1.0", false, e.bin), t.TempDir())
	first.From, first.Client = e.src.From, e.src.Client
	if err := first.Update(t.Context(), "0.2.0"); err != nil {
		t.Fatal(err)
	}
	feed(e.m, e.key("y"))
	e.installed("0.2.0")
	if want := "This window changed nothing: the arbor file changed since this window opened, so quit Arbor and open it again"; e.m.notice != want {
		t.Errorf("notice %q, want %q", e.m.notice, want)
	}
	if e.m.Reopen() {
		t.Error("it reopens")
	}
}

func TestAnUpdateStoppedWhileTheFileWasReplacedDoesNotSayTheOldArborStays(t *testing.T) {
	for _, why := range []error{selfupdate.ErrStopped, errors.New("the disk is full")} {
		e := newUpdateEnv(t, 120)
		e.tick()
		e.wait()
		e.key("y")
		if err := os.WriteFile(e.bin, []byte("another arbor"), 0o755); err != nil {
			t.Fatal(err)
		}
		send(e.m, updateDoneMsg{version: "0.2.0", found: e.src.Saved(), err: why, moved: e.src.Replaced()})
		if !strings.Contains(e.m.notice, "the arbor file changed since this window opened") || strings.Contains(e.m.notice, "stays as it was") {
			t.Errorf("%v: notice %q", why, e.m.notice)
		}
	}
}

func TestAnUpdateAnotherWindowIsAtDoesNotSayTheOldArborStays(t *testing.T) {
	e := newUpdateEnv(t, 120)
	e.tick()
	e.wait()
	e.key("y")
	send(e.m, updateDoneMsg{version: "0.2.0", found: e.src.Saved(), err: selfupdate.ErrBusy})
	if e.m.notice != "Arbor was not updated: another Arbor window is updating it right now" {
		t.Errorf("notice %q", e.m.notice)
	}
}
