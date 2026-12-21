package tmuxdesk

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

type quitRig struct {
	d    *Desk
	run  func(...string) string
	log  string
	pane string
	pid  int
}

var agyQuit = programs.ByID(programs.IDAntigravity).Quit()

func newQuitRig(t *testing.T, mode string) *quitRig {
	t.Helper()
	d, run := privateDesk(t)
	d.PollEvery, d.quitShow, d.quitEnd = 50*time.Millisecond, 2*time.Second, 2*time.Second
	stand, err := filepath.Abs(filepath.Join("testdata", "quit-standin.sh"))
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
	for !strings.Contains(r.screen(), "kid stand-in") {
		if time.Now().After(deadline) {
			t.Fatal("the stand-in did not start")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return r
}

func (r *quitRig) screen() string {
	return r.run("capture-pane", "-p", "-t", r.pane)
}

func (r *quitRig) entered() string {
	data, _ := os.ReadFile(r.log)
	return string(data)
}

func (r *quitRig) paneGone() bool {
	return !strings.Contains(r.run("list-panes", "-a", "-F", "#{pane_id}"), r.pane+"\n")
}

const typedExit = "key /\nkey e\nkey x\nkey i\nkey t\n"

func TestQuitStartedTypesTheProgramsOwnQuitAndItEnds(t *testing.T) {
	r := newQuitRig(t, "")
	out, try, err := r.d.QuitStarted(context.Background(), "kid", r.pane, r.pid, agyQuit)
	if err != nil || !try.Entered || !try.Quit || try.Why != "" || out != AlreadyGone {
		t.Fatalf("quit = %v %+v %v", out, try, err)
	}
	if got := r.entered(); got != typedExit+"enter /exit\n" {
		t.Errorf("keys %q", got)
	}
	if !r.paneGone() {
		t.Error("the pane is still there")
	}
}

func TestQuitStartedEndsThePaneWhenTheProgramStaysAfterItsQuit(t *testing.T) {
	r := newQuitRig(t, "stay")
	out, try, err := r.d.QuitStarted(context.Background(), "kid", r.pane, r.pid, agyQuit)
	if err != nil || !try.Entered || try.Quit || out != Stopped {
		t.Fatalf("quit = %v %+v %v", out, try, err)
	}
	if got := r.entered(); got != typedExit+"enter /exit\n" {
		t.Errorf("keys %q", got)
	}
	if !r.paneGone() {
		t.Error("the pane was not ended")
	}
}

func TestQuitStartedTypesNothingIntoAPaneThatIsNotTheRecordedOne(t *testing.T) {
	r := newQuitRig(t, "")
	_, try, err := r.d.QuitStarted(context.Background(), "kid", r.pane, r.pid+100000, agyQuit)
	if try.Entered || !errors.Is(err, ErrNotStartedHere) {
		t.Fatalf("try %+v, err %v", try, err)
	}
	_, try, err = r.d.QuitStarted(context.Background(), "other", r.pane, r.pid, agyQuit)
	if try.Entered || !errors.Is(err, ErrNotStartedHere) {
		t.Fatalf("another session: try %+v, err %v", try, err)
	}
	if r.paneGone() || r.entered() != "" {
		t.Errorf("something reached a pane that is not the recorded one: %q", r.entered())
	}
}
