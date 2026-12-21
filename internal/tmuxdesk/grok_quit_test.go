package tmuxdesk

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func newGrokQuitRig(t *testing.T, mode string) *quitRig {
	t.Helper()
	d, run := privateDesk(t)
	d.PollEvery, d.quitShow, d.quitEnd = 50*time.Millisecond, 2*time.Second, 2*time.Second
	stand, err := filepath.Abs(filepath.Join("testdata", "grok-quit-standin.sh"))
	if err != nil {
		t.Fatal(err)
	}
	r := &quitRig{d: d, run: run, log: filepath.Join(t.TempDir(), "keys.log")}
	out := run("new-session", "-d", "-s", "kid", "-x", "100", "-y", "30", "-P", "-F", "#{pane_id}\t#{pane_pid}", "/bin/sh", stand, r.log, mode)
	pane, pid, _ := strings.Cut(strings.TrimSpace(out), "\t")
	r.pane = pane
	if r.pid, err = strconv.Atoi(pid); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(r.screen(), "Grok 4.7") {
		if time.Now().After(deadline) {
			t.Fatal("the stand-in did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return r
}

func TestDOnAGrokAgentTypesItsExitAtAnEmptyBoxAndItEnds(t *testing.T) {
	r := newGrokQuitRig(t, "")
	out, try, err := r.d.QuitStarted(context.Background(), "kid", r.pane, r.pid, programs.ByID(programs.IDGrok).Quit())
	if err != nil || !try.Entered || !try.Quit || try.Why != "" || out != AlreadyGone {
		t.Fatalf("quit = %v %+v %v", out, try, err)
	}
	if got := r.entered(); got != typedExit+"enter /exit\n" {
		t.Errorf("keys %q", got)
	}
}

func TestDOnAGrokAgentTypesNothingWhileItWorksOrHasADraft(t *testing.T) {
	for mode, why := range map[string]string{
		"busy":  "Arbor did not type /exit: it is working",
		"draft": "Arbor did not type /exit: something is already typed in its input box",
	} {
		r := newGrokQuitRig(t, mode)
		try := r.d.tryQuit(context.Background(), "kid", r.pane, r.pid, programs.ByID(programs.IDGrok).Quit())
		if try.Entered || try.Why != why {
			t.Errorf("%s: %+v, want %q", mode, try, why)
		}
		if got := r.entered(); got != "" {
			t.Errorf("%s: keys reached the program: %q", mode, got)
		}
		_, _ = r.d.StopStarted(context.Background(), "kid", r.pane, r.pid)
		_ = os.Remove(r.log)
	}
}

func TestGrokQuitIsPickedOnlyByItsOwnMenuRow(t *testing.T) {
	q := programs.ByID(programs.IDGrok).Quit()
	if !quitPicked(grokScreen(t, "exit-picked"), q) || !quitPicked(grokScreen(t, "exit-picked-80x24"), q) {
		t.Error("the real menu with /exit picked is not seen")
	}
	for _, name := range []string{"slash-menu", "idle-empty", "idle-draft"} {
		if quitPicked(grokScreen(t, name), q) {
			t.Errorf("%s: /exit read as picked", name)
		}
	}
}

func TestWAndRestartLeaveAGrokAgentAloneUnlessItIsSeenIdle(t *testing.T) {
	q := programs.ByID(programs.IDGrok).Quit()
	for mode, want := range map[string]string{
		"":      "",
		"busy":  "it is working",
		"draft": "something is already typed in its input box",
	} {
		r := newGrokQuitRig(t, mode)
		if got := r.d.QuitBlocked(context.Background(), "kid", r.pane, r.pid, q); got != want {
			t.Errorf("%q: %q, want %q", mode, got, want)
		}
		if got := r.d.QuitBlocked(context.Background(), "other", r.pane, r.pid, q); got == "" {
			t.Errorf("%q: a pane outside its session was not blocked", mode)
		}
		if got := r.entered(); got != "" {
			t.Errorf("%q: keys reached the program: %q", mode, got)
		}
		_, _ = r.d.StopStarted(context.Background(), "kid", r.pane, r.pid)
		_ = os.Remove(r.log)
	}
}
