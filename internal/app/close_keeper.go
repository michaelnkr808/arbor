package app

import (
	"errors"
	"os"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file keeps this window's close claims alive.
//
// The idea in plain words: a claim says "this window is closing that agent"
// to every other window, and it lasts only a few minutes (closeClaimLease),
// so a window that dies frees its agents soon. While the window lives, a
// keeper of its own renews every claim it holds every closeKeepEvery, on a
// goroutine: a poll that fails, a project another window holds, an editor
// that has the terminal, or anything else that stalls the screen does not
// let a live close's claim run out. A claim the keeper finds taken by
// another window, or run out, is lost: the close stops before its next
// action (closeClaimLost) and does nothing more to the agent. The keeper
// stops when no claim is left and when Arbor ends (before the claims go
// back).

// closeKeepEvery is how often the keeper renews the claims (a var so tests
// can make it short).
var closeKeepEvery = 30 * time.Second

// errClaimLost means the close's claim was taken by another window or ran
// out: the close does nothing more.
var errClaimLost = errors.New("its claim was taken over by another window or ran out")

// lostKind says how a close's claim was lost.
type lostKind int

const (
	lostNone   lostKind = iota
	lostOther           // another window holds it now
	lostRanOut          // its end passed with nobody renewing it: Arbor was not running (suspended, or stalled)
)

// closeKeeper renews this window's close claims. Every method is safe from
// any goroutine.
type closeKeeper struct {
	ws *workspace.Workspace

	mu      sync.Mutex
	claims  map[string]workspace.CloseClaim // by claim key: what the keeper renews
	lost    map[string]lostKind             // tokens whose claim was lost, and how
	back    map[string]bool
	running bool
	stop    chan struct{} // closes to stop the running goroutine
	done    chan struct{} // closed when it has stopped
	closed  bool          // Arbor ends: nothing starts again
	cutAt   time.Time
	leftAt  time.Time
}

// keeperMu makes the keeper's creation safe: the first use may come from two
// goroutines at once (a quit's give-back command and the shutdown on the way
// out), and each must get the one keeper, not make its own. It is one mutex
// for every window of the process; the creation is a few assignments.
var keeperMu sync.Mutex

// keeper is this window's claim keeper, made on first use.
func (m *Model) keeper() *closeKeeper {
	keeperMu.Lock()
	defer keeperMu.Unlock()
	if m.claimKeeper == nil {
		m.claimKeeper = &closeKeeper{ws: m.ws, claims: map[string]workspace.CloseClaim{}, lost: map[string]lostKind{}, back: map[string]bool{}}
	}
	return m.claimKeeper
}

// hold has the keeper renew this claim (written already) from now on, and
// starts it when it is not running. A claim it holds under the same key is
// replaced (a lead started again names its new pane).
func (k *closeKeeper) hold(key string, c workspace.CloseClaim) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.closed || c.Token == "" || k.lost[c.Token] != lostNone {
		return
	}
	if old, ok := k.claims[key]; ok && old.Token == c.Token && old.Until.After(c.Until) {
		c.Until = old.Until // the keeper renewed it since
	}
	k.claims[key] = c
	if !k.running {
		k.running = true
		k.stop, k.done = make(chan struct{}), make(chan struct{})
		go k.loop(k.stop, k.done)
	}
}

// drop stops renewing the claim (its close ended: it is given back).
func (k *closeKeeper) drop(key, token string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if c, ok := k.claims[key]; ok && c.Token == token {
		delete(k.claims, key)
	}
}

func (k *closeKeeper) givingBack(token string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if token != "" {
		k.back[token] = true
	}
}

func (k *closeKeeper) giveBackFailed(token string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.back, token)
}

func (k *closeKeeper) isGivingBack(token string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.back[token]
}

// isLost reports whether the keeper found the claim of this token taken by
// another window or run out.
func (k *closeKeeper) isLost(token string) bool { return k.lostHow(token) != lostNone }

// lostHow is how the keeper found the claim of this token lost (lostNone when
// it did not).
func (k *closeKeeper) lostHow(token string) lostKind {
	k.mu.Lock()
	defer k.mu.Unlock()
	if token == "" {
		return lostNone
	}
	return k.lost[token]
}

// until is when the claim of this key and token runs out as the keeper last
// wrote it, zero when the keeper does not hold it.
func (k *closeKeeper) until(key, token string) time.Time {
	k.mu.Lock()
	defer k.mu.Unlock()
	if c, ok := k.claims[key]; ok && c.Token == token {
		return c.Until
	}
	return time.Time{}
}

// isRunning reports whether the keeper's goroutine runs.
func (k *closeKeeper) isRunning() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.running
}

// shutdown stops the keeper for good and waits until it has stopped (a
// renewal under way finishes first), so no renewal comes after the claims
// are given back.
func (k *closeKeeper) shutdown() {
	k.mu.Lock()
	k.closed = true
	running, stop, done := k.running, k.stop, k.done
	if running {
		close(stop)
		k.running = false
	}
	k.mu.Unlock()
	if running {
		<-done
	}
}

// loop renews the claims every closeKeepEvery until it is stopped or no claim
// is left. A round that can't reach Arbor's home is only skipped: a home that
// can't be read for a moment (a disk that sleeps, a share that drops) is not
// the end of the close.
func (k *closeKeeper) loop(stop, done chan struct{}) {
	defer close(done)
	t := time.NewTicker(closeKeepEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		if !k.renew(stop) {
			return
		}
	}
}

// renew is one round: each claim held is checked in the file and renewed
// for a whole lease. Only two things make a claim lost, and it is not
// written again then: another window holds it now, or its end has passed
// with nobody renewing it (the window was not running). A file or a home that
// can't be read now is not a loss: the claim is written again on the next
// round. One the file lost before its end (a damaged file moved aside) is
// written again. false when the keeper is to stop (no claim left, stopped).
func (k *closeKeeper) renew(stop chan struct{}) bool {
	k.mu.Lock()
	if len(k.claims) == 0 {
		k.running = false
		k.mu.Unlock()
		return false
	}
	held := make(map[string]workspace.CloseClaim, len(k.claims))
	for key, c := range k.claims {
		held[key] = c
	}
	k.mu.Unlock()
	now := time.Now()
	inFile, readErr := k.ws.CloseClaims(now)
	_, homeErr := os.Stat(k.ws.Home()) // can't be reached now: nothing is written this round
	if homeErr != nil && readErr == nil {
		readErr = homeErr
	}
	for key, c := range held {
		select {
		case <-stop:
			return false
		default:
		}
		how := lostNone
		switch cur, ok := inFile[key]; {
		case readErr != nil && !now.Before(c.Until):
			how = lostRanOut // can't read the file, and its end has passed: nobody renewed it
		case readErr != nil:
		case ok && cur.Token != c.Token:
			how = lostOther
		case !ok && !now.Before(c.Until):
			how = lostRanOut
		}
		next := c
		next.Until = time.Now().Add(closeClaimFor())
		if how == lostNone && homeErr != nil {
			continue // the home is out of reach now (writing would make a new, empty one): the next round tries again
		}
		if how == lostNone {
			if err := k.ws.ClaimClose(key, next, time.Now()); errors.Is(err, workspace.ErrCloseClaimed) {
				how = lostOther
			} else if err != nil {
				continue // the file can't be changed now: the next round tries again
			}
		}
		k.mu.Lock()
		still, ok := k.claims[key]
		switch {
		case how != lostNone:
			k.lost[c.Token] = how
			if ok && still.Token == c.Token {
				delete(k.claims, key)
			}
		case ok && still.Token == c.Token:
			still.Until = next.Until
			k.claims[key] = still
		default:
			// Dropped while it was renewed: its close gave it back, maybe
			// before this write; give it back again.
			k.mu.Unlock()
			_ = k.ws.ReleaseClose(key, c.Token, time.Now())
			continue
		}
		k.mu.Unlock()
	}
	return true
}

// closeClaimLost reports whether the close's claim is lost: the keeper
// found it lost, another window holds it now, or it ran out (the file no
// longer has it and the keeper's end for it has passed). Every action of a
// close asks it first (or the same in its command, closeLostCheck).
func (m *Model) closeClaimLost(r *closeState) bool {
	return m.closeLostHow(r) != lostNone
}

// closeLostHow is how the close's claim was lost, lostNone when it was not.
func (m *Model) closeLostHow(r *closeState) lostKind {
	if r.token == "" {
		return lostNone
	}
	return m.closeLostKind()(r.claimKey, r.token)
}

// closeLostCheck is closeClaimLost for a command (any goroutine).
func (m *Model) closeLostCheck() func(key, token string) bool {
	how := m.closeLostKind()
	return func(key, token string) bool { return how(key, token) != lostNone }
}

// closeLostKind says how the claim of this key and token was lost (any
// goroutine). Only a claim another window holds, or one past its end, is
// lost: a file that can't be read now says nothing, so the close goes on.
func (m *Model) closeLostKind() func(key, token string) lostKind {
	ws, k := m.ws, m.keeper()
	return func(key, token string) lostKind {
		if how := k.lostHow(token); how != lostNone {
			return how
		}
		now := time.Now()
		end := k.until(key, token)
		claims, err := ws.CloseClaims(now)
		if err != nil {
			if !end.IsZero() && !now.Before(end) {
				return lostRanOut // can't read the file, but its end has passed
			}
			return lostNone // can't tell (a damaged file, a busy home): the claim's own write settles it
		}
		if c, ok := claims[key]; ok {
			if c.Token != token {
				return lostOther
			}
			return lostNone
		}
		if now.Before(end) {
			return lostNone
		}
		return lostRanOut
	}
}

// markLost records that the claim of this token was found taken (a re-claim
// after a damaged file came back refused).
func (k *closeKeeper) markLost(key, token string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.lost[token] = lostOther
	if c, ok := k.claims[key]; ok && c.Token == token {
		delete(k.claims, key)
	}
}

// closeTakenOver ends a close whose claim is lost, before its next action
// (what): nothing more is typed into the agent, and this window neither
// stops nor starts it. The claim is not given back: it is not this
// window's any more. A project's close counts the agent "taken over by
// another window" (or "its lock ran out") and goes on.
func (m *Model) closeTakenOver(r *closeState, what string) tea.Cmd {
	name := r.shown()
	how := m.closeLostHow(r)
	why := "its claim was taken over by another window"
	if how == lostRanOut {
		why = closeRanOutWhy()
	}
	_ = m.closeLog(r, "Close of "+common.Quoted(name)+" stopped before "+what+": "+why+"; this window does nothing more to it")
	m.keeper().drop(r.claimKey, r.token)
	var drop tea.Cmd
	if ws, key, token := m.ws, r.claimKey, r.token; token != "" && !m.closeJournalKeep(r) {
		drop = func() tea.Msg { _ = ws.DropCloseJournal(key, token); return nil }
	}
	r.token = ""
	release := closeCmds(drop, m.closeClear(r))
	m.notice = "Not closed: " + name + ": " + closeLostNotice(how) + "; nothing more was done to it here"
	return release
}

// closeRanOutWhy says, in plain words, that a close's lock ran out because
// Arbor was not running: the window was suspended (Ctrl+Z, a laptop asleep) or
// stalled for longer than the lock lasts, so nobody renewed it.
func closeRanOutWhy() string {
	return "the close's lock on the agent ran out while Arbor was not running (suspended, or stalled for more than " +
		common.Plural(max(int(closeClaimFor().Minutes()), 1), "minute") + ")"
}

// closeLostNotice is the notice's reason for a lost claim.
func closeLostNotice(how lostKind) string {
	if how == lostRanOut {
		return closeRanOutWhy()
	}
	return "taken over by another window"
}
