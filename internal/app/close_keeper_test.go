package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The claim keeper (close_keeper.go) and a lost claim: the keeper renews on
// its own, stops when idle and on shutdown, and a close whose claim was
// taken by another window or ran out stops before each of its actions.

// stealClaim has another window take the claim of key (this window's ran
// out first).
func stealClaim(t *testing.T, m *Model, key, token string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; {
		_ = m.ws.ReleaseClose(key, token, time.Now())
		err := m.ws.ClaimClose(key, workspace.CloseClaim{Token: "other-window", Session: "x", Until: time.Now().Add(time.Hour)}, time.Now())
		if err == nil {
			return
		}
		if !errors.Is(err, workspace.ErrCloseClaimed) || time.Now().After(end) {
			t.Fatal(err)
		}
	}
}

// runOutClaim makes the claim of key run out, as it does while the window
// is suspended (Ctrl+Z) for longer than the lease: the file no longer has
// it and the keeper's end for it has passed.
func runOutClaim(t *testing.T, m *Model, key, token string) {
	t.Helper()
	_ = m.ws.ReleaseClose(key, token, time.Now())
	k := m.keeper()
	k.mu.Lock()
	if c, ok := k.claims[key]; ok && c.Token == token {
		c.Until = time.Now().Add(-time.Second)
		k.claims[key] = c
	}
	k.mu.Unlock()
}

// otherHolds reports whether another window's claim on key is untouched.
func otherHolds(m *Model, key string) bool {
	c, _ := m.ws.CloseClaims(time.Now())
	return c[key].Token == "other-window"
}

// Typing /close: an agent waiting its turn whose claim ran out meanwhile is
// not typed into when its turn comes.
func TestALostClaimStopsTheCloseBeforeTyping(t *testing.T) {
	r := newCloseEnv(t)
	r.startProjectClose(t)
	boss := itemOf(t, r.m, "boss")
	runOutClaim(t, r.m, boss.claimKey, boss.token)
	r.finishTeam(t, "idle")
	if inList(r.closeTyped(), r.paneOf("boss")) {
		t.Fatalf("typed /close into the lead: %v", r.closeTyped())
	}
	if !strings.HasPrefix(r.m.notice, "Closed 2 of 3 agents of") || !strings.Contains(closeLogText(r.m), "boss (the close's lock on the agent ran out while Arbor was not running") {
		t.Errorf("summary %q, log %s", r.m.notice, closeLogText(r.m))
	}
}

// The stop: a close whose claim another window took (or that ran out while
// the window was suspended) stops nothing.
func TestALostClaimStopsTheCloseBeforeTheStop(t *testing.T) {
	for _, how := range []string{"taken", "ran out"} {
		t.Run(how, func(t *testing.T) {
			r := newCloseEnv(t)
			r.ask(t, "spec")
			key, token := r.m.closing.claimKey, r.m.closing.token
			r.set(t, "spec", "working")
			if how == "taken" {
				stealClaim(t, r.m, key, token)
			} else {
				runOutClaim(t, r.m, key, token)
			}
			r.finish(t, "spec")
			// Taken by another window, or run out while Arbor was not running:
			// each says what is true.
			why := "taken over by another window"
			if how == "ran out" {
				why = "ran out while Arbor was not running"
			}
			if r.stops != 0 || len(r.starts) != 0 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, why) {
				t.Fatalf("stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
			}
			if how == "taken" && !otherHolds(r.m, key) {
				t.Error("the other window's claim was touched")
			}
		})
	}
}

// The fresh start: a claim lost while the stop ran starts nothing; the
// agent stays stopped. When another window took it, that window's close has
// it now (w is refused there, so the notice does not send the owner to w);
// when the claim only ran out, nobody holds it and w brings it back.
func TestALostClaimStopsTheCloseBeforeTheStart(t *testing.T) {
	for _, how := range []string{"taken", "ran out"} {
		t.Run(how, func(t *testing.T) {
			r := newCloseEnv(t)
			r.ask(t, "spec")
			key, token := r.m.closing.claimKey, r.m.closing.token
			wasStop := closeStop
			closeStop = func(m *Model, k string) tea.Cmd {
				cmd := wasStop(m, k)
				if how == "taken" {
					stealClaim(t, m, key, token) // taken while the stop runs
				} else {
					runOutClaim(t, m, key, token)
				}
				return cmd
			}
			t.Cleanup(func() { closeStop = wasStop })
			r.set(t, "spec", "working")
			r.finish(t, "spec")
			if r.stops != 1 || len(r.starts) != 0 || r.m.closing.phase != closeNone {
				t.Fatalf("stops %d starts %v phase %v notice %q", r.stops, r.starts, r.m.closing.phase, r.m.notice)
			}
			if how == "taken" {
				if !strings.Contains(r.m.notice, "the other window's close has it now") || strings.Contains(r.m.notice, "w brings") {
					t.Errorf("notice %q", r.m.notice)
				}
				if !otherHolds(r.m, key) {
					t.Error("the other window's claim was touched")
				}
			} else if !strings.Contains(r.m.notice, "nobody holds it: w brings its old conversation back") {
				t.Errorf("notice %q", r.m.notice)
			}
		})
	}
}

// The lead's first message: not typed once its claim is lost.
func TestALostClaimStopsTheCloseBeforeTheFirstMessage(t *testing.T) {
	r := newCloseEnv(t)
	r.ask(t, "boss")
	r.set(t, "boss", "working")
	r.finish(t, "boss")
	if r.m.closing.phase != closeGreeting {
		t.Fatalf("phase %v %q", r.m.closing.phase, r.m.notice)
	}
	stealClaim(t, r.m, r.m.closing.claimKey, r.m.closing.token)
	r.list(nil, "boss")
	r.poll(t)
	r.afterPoll()
	if got := r.send.all(); len(got) != 1 || r.m.closing.phase != closeNone || !strings.Contains(r.m.notice, "taken over by another window") {
		t.Errorf("typed %v phase %v notice %q", got, r.m.closing.phase, r.m.notice)
	}
}

// fastKeeper makes the keeper renew every few milliseconds.
func fastKeeper(t *testing.T) {
	was := closeKeepEvery
	closeKeepEvery = 20 * time.Millisecond
	t.Cleanup(func() { closeKeepEvery = was })
}

// keeperWait waits (a few seconds at most) for ok.
func keeperWait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The keeper renews with no poll and nothing else from the screen (a poll
// that fails, a project another window holds, an editor in the terminal:
// none of them runs the screen's loop), for a close under way and for an
// agent waiting its turn.
func TestTheKeeperRenewsWithoutPolls(t *testing.T) {
	fastKeeper(t)
	r := newCloseEnv(t)
	r.startProjectClose(t)
	before, _ := r.m.ws.CloseClaims(time.Now())
	for _, name := range []string{"spec", "boss"} {
		key := workspace.CloseKey(r.a.ID, name)
		keeperWait(t, name+"'s renewal", func() bool {
			c, _ := r.m.ws.CloseClaims(time.Now())
			return c[key].Until.After(before[key].Until)
		})
	}
}

// A claim the keeper finds taken, or run out: the close stops at its next
// look, stopping nothing, and the keeper does not write it again.
func TestTheKeeperFindsAClaimTaken(t *testing.T) {
	fastKeeper(t)
	r0 := newCloseEnv(t)
	r0.ask(t, "spec")
	key0, token0 := r0.m.closing.claimKey, r0.m.closing.token
	runOutClaim(t, r0.m, key0, token0)
	keeperWait(t, "the keeper to find it run out", func() bool {
		if r0.m.keeper().until(key0, token0).After(time.Now()) {
			runOutClaim(t, r0.m, key0, token0)
		}
		return r0.m.keeper().isLost(token0)
	})
	if c, _ := r0.m.ws.CloseClaims(time.Now()); c[key0].Token != "" {
		t.Errorf("the keeper wrote a claim that ran out again: %+v", c[key0])
	}

	r := newCloseEnv(t)
	r.ask(t, "spec")
	key, token := r.m.closing.claimKey, r.m.closing.token
	stealClaim(t, r.m, key, token)
	keeperWait(t, "the keeper to find it lost", func() bool { return r.m.keeper().isLost(token) })
	r.set(t, "spec", "working")
	if r.m.closing.phase != closeNone || r.stops != 0 || !strings.Contains(r.m.notice, "taken over by another window") {
		t.Errorf("phase %v stops %d notice %q", r.m.closing.phase, r.stops, r.m.notice)
	}
	if !otherHolds(r.m, key) {
		t.Error("the keeper wrote over the other window's claim")
	}
}

// The keeper stops when no claim is left, and for good on shutdown, before
// the claims go back: nothing is written after.
func TestTheKeeperStopsWhenIdleAndOnShutdown(t *testing.T) {
	fastKeeper(t)
	r := newCloseEnv(t)
	r.ask(t, "spec")
	if !r.m.keeper().isRunning() {
		t.Fatal("the keeper does not run during a close")
	}
	closeStep(r.m, command(r.m, "close off"))
	keeperWait(t, "the keeper to stop when idle", func() bool { return !r.m.keeper().isRunning() })

	r2 := newCloseEnv(t)
	r2.startProjectClose(t)
	r2.m.Shutdown()
	if r2.m.keeper().isRunning() {
		t.Error("the keeper runs after the shutdown")
	}
	time.Sleep(10 * closeKeepEvery)
	if c, _ := r2.m.ws.CloseClaims(time.Now()); len(c) != 0 {
		t.Errorf("claims written after the shutdown: %+v", c)
	}
	r2.m.keeper().hold("k", workspace.CloseClaim{Token: "t", Until: time.Now().Add(time.Minute)})
	if r2.m.keeper().isRunning() {
		t.Error("the keeper started again after the shutdown")
	}
}
