package app

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// holdClaimFileLock takes the close-claims file's lock, as another Arbor
// window changing its claims does; the returned func lets it go.
func holdClaimFileLock(t *testing.T, home string) func() {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(home, workspace.CloseClaimFile+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return func() { f.Close() }
}

// A claim that can't be given back (the claim file can't be read) is tried
// again, and then the owner is told, with the agent's name and that it clears
// by itself.
func TestAFailedReleaseIsRetriedAndReported(t *testing.T) {
	r := newCloseEnv(t)
	oldTries, oldPause := closeReleaseTries, closeReleasePause
	closeReleaseTries, closeReleasePause = 2, 10*time.Millisecond
	t.Cleanup(func() { closeReleaseTries, closeReleasePause = oldTries, oldPause })
	r.ask(t, "spec")
	path := filepath.Join(r.m.ws.Home(), workspace.CloseClaimFile)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("running as a user who reads any file")
	}
	cmd := command(r.m, "close off")
	for _, msg := range messages(cmd) {
		if msg != nil {
			r.m.Update(msg)
		}
	}
	if !strings.Contains(r.m.notice, "Could not give back the close claim on spec") || !strings.Contains(r.m.notice, "clears by itself when it expires at") {
		t.Errorf("notice %q", r.m.notice)
	}
}

// A claim the file no longer holds (a damaged file was moved aside, in this
// window or another) is claimed again on the close's next look, and a damaged
// file moved aside is named to the owner on the next poll.
func TestAMissingClaimComesBackOnTheNextLook(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "spec")
	key := r.m.closing.claimKey
	path := filepath.Join(r.m.ws.Home(), workspace.CloseClaimFile)
	if err := os.WriteFile(path, []byte("{damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r.m.closeHolds("solo", "") {
		t.Error("a damaged file holds every agent")
	}
	r.set(t, "spec", "working") // the poll and the close's look after it
	if c, err := r.m.ws.CloseClaims(time.Now()); err != nil || c[key].Token != r.m.closing.token {
		t.Errorf("the claim did not come back: %+v %v", c, err)
	}
	if !strings.Contains(r.m.notice, "was damaged: Arbor moved it to") || !strings.Contains(r.m.notice, "refresh-claims.damaged-") {
		t.Errorf("notice %q", r.m.notice)
	}
}

// Renewing a close's claim and giving it back wait for the claim file's
// lock, which another window may hold: the keeper renews on a goroutine of
// its own and the give-back runs in a command, never on the screen thread,
// and both still happen once the lock is free.
func TestCloseClaimFileWaitsAreOffTheScreenThread(t *testing.T) {
	was := closeKeepEvery
	closeKeepEvery = 20 * time.Millisecond
	t.Cleanup(func() { closeKeepEvery = was })
	r := newCloseEnv(t)
	r.ask(t, "spec")
	key := r.m.closing.claimKey
	home := r.m.ws.Home()
	before, _ := r.m.ws.CloseClaims(time.Now())

	// The renewal: the screen thread never waits for it.
	r.list(map[string]string{"spec": "working"})
	r.poll(t)
	r.m.closing.busy = false
	release := holdClaimFileLock(t, home)
	start := time.Now()
	cmd := r.m.closeAfterPoll()
	if d := time.Since(start); d > time.Second {
		t.Errorf("the look after a poll held the screen thread for %v", d.Round(100*time.Millisecond))
	}
	release()
	for _, msg := range messages(cmd) {
		if msg != nil {
			r.m.Update(msg)
		}
	}
	renewed := false
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !renewed; time.Sleep(20 * time.Millisecond) {
		c, _ := r.m.ws.CloseClaims(time.Now())
		renewed = c[key].Until.After(before[key].Until)
	}
	if !renewed {
		t.Errorf("the claim file was not renewed: %+v", before[key])
	}

	// Giving it back: :close off.
	release = holdClaimFileLock(t, home)
	start = time.Now()
	cmd = command(r.m, "close off")
	if d := time.Since(start); d > time.Second {
		t.Errorf("giving the claim back held the screen thread for %v", d.Round(100*time.Millisecond))
	}
	if r.m.closing.phase != closeNone {
		t.Errorf("not cancelled: %v %q", r.m.closing.phase, r.m.notice)
	}
	release()
	for _, msg := range messages(cmd) {
		if msg != nil {
			r.m.Update(msg)
		}
	}
	if r.m.ws.ClosingAgent("spec", "", time.Now()) {
		t.Error("the claim outlived the close")
	}
}
