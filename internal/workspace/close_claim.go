package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Which agent a :close is working on, across every Arbor window.
//
// The idea in plain words: a close holds its agent for a while (it types
// /close, waits, stops it and starts it fresh). Two windows must never close
// the same agent, and no autopilot run or stale-brief nudge may type into it
// in the middle of one. So before it types anything a close claims the agent
// in one small file in Arbor's home, under a lock, keyed by the agent's
// project and plain name; the claim expires by itself (a few minutes), is
// renewed every 30 seconds by the window's keeper (internal/app close_keeper.go)
// for as long as the close lives, and is given back when the close ends.
//
// The file keeps the name :refresh gave it (refresh-claims.json) and the same
// shape: :refresh was a close for leads only, its entries were keyed the same
// way, so a claim an older Arbor window wrote is still read and respected.

// CloseClaimFile is the file's name in the Arbor home.
const CloseClaimFile = "refresh-claims.json"

// CloseClaim is one agent being closed.
type CloseClaim struct {
	Token   string    `json:"token"`   // the window's close that holds it
	Session string    `json:"session"` // the agent's tmux session and pane when claimed
	Pane    string    `json:"pane"`
	Until   time.Time `json:"until"`
}

type closeClaimFile struct {
	Claims map[string]CloseClaim `json:"claims"`
}

// ErrCloseClaimed means another window's close holds the agent.
var ErrCloseClaimed = errors.New("it is being closed in another window")

var errClaimBusy = errors.New(CloseClaimFile + " is being changed by another Arbor window")

// CloseKey is an agent's key in the file: its project and its plain name.
func CloseKey(projectID, name string) string { return projectID + "/" + sessionName(name) }

func (w *Workspace) closeClaimPath() string { return filepath.Join(w.home, CloseClaimFile) }

// CloseClaimPath is the claim file's path (for a reason that names it).
func (w *Workspace) CloseClaimPath() string { return w.closeClaimPath() }

// CloseClaims reads the claims that have not expired at now.
func (w *Workspace) CloseClaims(now time.Time) (map[string]CloseClaim, error) {
	var f closeClaimFile
	if _, err := readJSON(w.closeClaimPath(), &f); err != nil {
		return map[string]CloseClaim{}, err
	}
	out := map[string]CloseClaim{}
	for k, c := range f.Claims {
		if c.Until.After(now) {
			out[k] = c
		}
	}
	return out, nil
}

// CloseClaimsHealed is CloseClaims, except that a damaged file is moved aside
// first (healCloseClaims), so a damaged file never reads as "every agent is
// being closed". An error is a file that can't be read at all, or one
// another window is changing right now.
func (w *Workspace) CloseClaimsHealed(now time.Time) (map[string]CloseClaim, error) {
	claims, err := w.CloseClaims(now)
	if err != nil && damagedJSON(err) && w.healCloseClaims() == nil {
		claims, err = w.CloseClaims(now)
	}
	return claims, err
}

// FindCloseClaim is the claim among claims that holds the agent in this tmux
// session or pane.
func FindCloseClaim(claims map[string]CloseClaim, session, pane string) (CloseClaim, bool) {
	for _, c := range claims {
		if (pane != "" && c.Pane == pane) || (session != "" && SameAgentName(c.Session, session)) {
			return c, true
		}
	}
	return CloseClaim{}, false
}

// ClosingAgent reports whether an unexpired claim holds the agent in this
// tmux session or pane. A damaged file is moved aside first
// (CloseClaimsHealed), so it never counts as "every agent is being closed";
// a file that can't be read at all, or one another window is changing right
// now, counts as held.
func (w *Workspace) ClosingAgent(session, pane string, now time.Time) bool {
	claims, err := w.CloseClaimsHealed(now)
	if err != nil {
		return true // can't tell: count it as held
	}
	_, held := FindCloseClaim(claims, session, pane)
	return held
}

// ClaimClose claims the agent with this key for the close token until
// c.Until (the same token claims again to renew it). ErrCloseClaimed when
// another token holds it.
func (w *Workspace) ClaimClose(key string, c CloseClaim, now time.Time) error {
	return w.changeCloseClaims(now, func(all map[string]CloseClaim) error {
		if old, ok := all[key]; ok && old.Token != c.Token {
			return ErrCloseClaimed
		}
		all[key] = c
		return nil
	})
}

// ReleaseClose gives the claim back (only the token that holds it can).
func (w *Workspace) ReleaseClose(key, token string, now time.Time) error {
	return w.changeCloseClaims(now, func(all map[string]CloseClaim) error {
		if old, ok := all[key]; ok && old.Token == token {
			delete(all, key)
		}
		return nil
	})
}

func (w *Workspace) TakeCloseClaims(pick func(key string, c CloseClaim) bool) (map[string]CloseClaim, error) {
	all, err := w.CloseClaims(time.Time{})
	if err != nil {
		return nil, err
	}
	any := false
	for key, c := range all {
		any = any || pick(key, c)
	}
	if !any {
		return nil, nil
	}
	taken := map[string]CloseClaim{}
	err = w.changeCloseClaims(time.Time{}, func(all map[string]CloseClaim) error {
		for key, c := range all {
			if pick(key, c) {
				taken[key] = c
				delete(all, key)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return taken, nil
}

// changeCloseClaims changes the claims under the file's lock, dropping the
// expired ones, and writes them back atomically. A damaged file is moved
// aside (moveDamagedClaims) and the change starts from an empty list; a file
// that can't be read at all refuses the change with the reason.
func (w *Workspace) changeCloseClaims(now time.Time, change func(map[string]CloseClaim) error) error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return err
	}
	lock, err := flockFor(w.closeClaimPath()+".lock", 3*time.Second, errClaimBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	all, err := w.CloseClaims(now)
	if err != nil {
		if !damagedJSON(err) {
			return err
		}
		if err := w.moveDamagedClaims(); err != nil {
			return err
		}
		all = map[string]CloseClaim{}
	}
	if err := change(all); err != nil {
		return err
	}
	data, err := json.MarshalIndent(closeClaimFile{Claims: all}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(w.closeClaimPath(), data)
}

// ---- a damaged claims file ----
//
// A damaged file is never silently emptied and never left broken: it is
// moved aside inside Arbor's home under a dated name, a fresh file takes its
// place, and the owner is told which file was moved (TakeCloseClaimNotices).
// The claims it held come back by themselves: a :close in any window renews
// its claim on its next look when the file no longer holds it (ClaimClose
// with the same token creates a missing claim).

// damagedJSON reports whether a read error is a file that was read but is not
// valid JSON (as opposed to one that could not be read at all).
func damagedJSON(err error) bool {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	return errors.As(err, &syntax) || errors.As(err, &typ)
}

// moveDamagedClaims moves the damaged claims file aside to
// refresh-claims.damaged-<time>.json in Arbor's home and keeps a notice for
// the owner. The caller holds the file's lock.
func (w *Workspace) moveDamagedClaims() error {
	stamp := time.Now().Format("20060102-150405.000")
	base := strings.TrimSuffix(CloseClaimFile, ".json")
	dest := filepath.Join(w.home, base+".damaged-"+strings.ReplaceAll(stamp, ".", "-")+".json")
	if err := os.Rename(w.closeClaimPath(), dest); err != nil {
		return fmt.Errorf("%s is damaged and could not be moved aside: %w", w.closeClaimPath(), err)
	}
	w.mu.Lock()
	w.claimNotices = append(w.claimNotices, CloseClaimFile+" was damaged: Arbor moved it to "+dest+
		" and started a fresh one; a :close running in another window claims its agent again on its next look")
	w.mu.Unlock()
	return nil
}

// healCloseClaims moves a damaged claims file aside and writes a fresh, empty
// one, under the file's lock. It may run on the screen thread, so it waits
// for the lock only briefly (homeLockWait) and is busy otherwise.
func (w *Workspace) healCloseClaims() error {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return err
	}
	lock, err := flockFor(w.closeClaimPath()+".lock", homeLockWait, errClaimBusy)
	if err != nil {
		return err
	}
	defer lock.Release()
	if _, err := w.CloseClaims(time.Now()); err == nil || !damagedJSON(err) {
		return err // healed by another window meanwhile, or not a damaged file
	}
	if err := w.moveDamagedClaims(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(closeClaimFile{Claims: map[string]CloseClaim{}}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(w.closeClaimPath(), data)
}

// TakeCloseClaimNotices returns, once, what the owner should be told about
// the claims file (a damaged one this handle moved aside).
func (w *Workspace) TakeCloseClaimNotices() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.claimNotices
	w.claimNotices = nil
	return out
}

// TypingLockFile is the lock every Arbor window holds while it checks an
// agent's claims and types into it unasked (:close's "/close", the stale-brief
// nudge) or starts an autopilot run on it, so a check and the typing after it
// are never split by another window's claim or typing.
const TypingLockFile = "agent-typing.lock"

var errTypingBusy = errors.New("another Arbor window is typing into an agent; try again in a moment")

// IsTypingBusy reports whether err is TypingLock's "the lock stayed taken"
// (worth waiting for and trying again), not a failure of Arbor's home.
func IsTypingBusy(err error) bool { return errors.Is(err, errTypingBusy) }

// TypingLock takes the typing lock, waiting up to wait. Release gives it
// back. It is never taken on the screen thread.
func (w *Workspace) TypingLock(wait time.Duration) (*Lock, error) {
	return w.TypingLockCtx(context.Background(), wait)
}

func (w *Workspace) TypingLockCtx(ctx context.Context, wait time.Duration) (*Lock, error) {
	if err := w.checkDirInsideHome(w.home); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(w.home, dirMode); err != nil {
		return nil, err
	}
	return flockForCtx(ctx, filepath.Join(w.home, TypingLockFile), wait, errTypingBusy)
}
