package app

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Which agent a close holds.
//
// The idea in plain words: four places ask "does a close hold this agent?"
// (a row key pressed w, d, b, u, P or p on; :restart's plan; :autopilot; the
// stale-brief nudge), and they must all get the same answer, or one of them
// types into or stops an agent a close is working on. So there is one
// question, closeHoldOn, and each place only words its answer.
//
// An agent is known by three things, and a close may know it by any of them
// as it goes: its row key (a lead started again has a new one), its tmux
// session name and its pane (a lead started again has a new pane, and its
// name may change as well). A close holds the agent when any one of the three
// matches the old or the new identity of a close under way here, of an agent
// waiting its turn in a project's close, or of another window's claim.

// closeHoldKind says who holds the agent.
type closeHoldKind int

const (
	closeHeldByNone   closeHoldKind = iota
	closeHeldByRun                  // a close under way in this window (any phase, a lead's greeting too)
	closeHeldByQueue                // an agent waiting its turn in this window's project close
	closeHeldByWindow               // a claim in the claim file (another window's, or this window's own leftover)
	closeHeldUnread                 // the claim file can't be read: nobody can tell (see holds)
)

// closeHold is the answer of closeHoldOn.
type closeHold struct {
	kind  closeHoldKind
	run   *closeState // closeHeldByRun
	item  *closeItem  // closeHeldByQueue
	batch *closeBatch // closeHeldByQueue
	until time.Time   // closeHeldByWindow: when the claim runs out
	own   bool        // closeHeldByWindow: the claim is this window's own leftover (its close ended, the give-back failed)
	err   error       // closeHeldUnread: why the file can't be read
}

// holds reports whether the agent is held by a close that is known: this
// window's, one waiting its turn, or a claim in the file. An unreadable claim
// file holds nothing here: it blocks only the actions that could type into
// or stop an agent another window is closing (a new :close, a project's close
// and its lead's turn, :restart), each of which asks closeUnreadWhy.
func (h closeHold) holds() bool {
	return h.kind != closeHeldByNone && h.kind != closeHeldUnread
}

// closeUnreadWhy is the plain reason an action that needs the claim file
// refuses when it can't be read.
func (m *Model) closeUnreadWhy(err error) string { return closeUnreadText(m.ws.CloseClaimPath(), err) }

// closeUnreadText is that reason for a claim file at path (a command that has
// no Model in hand words it the same).
func closeUnreadText(path string, err error) string {
	return "can't read the close claims in " + path + ": " + common.CleanLine(err.Error(), 100)
}

// ownCloseToken reports whether a close token was made by this process (a
// window's tokens start with its pid, newCloseToken).
func ownCloseToken(token string) bool {
	return strings.HasPrefix(token, strconv.Itoa(os.Getpid())+"-")
}

// closeSame reports whether two tmux names are the same agent's (neither
// empty).
func closeSame(a, b string) bool {
	return a != "" && b != "" && workspace.SameAgentName(a, b)
}

// closeClaimsNow is one look at the claim file, for several questions at once.
type closeClaimsNow struct {
	claims map[string]workspace.CloseClaim
	err    error
}

// closeClaimsRead reads the claim file once (a damaged one is moved aside
// first, as ClosingAgent does).
func (m *Model) closeClaimsRead() closeClaimsNow {
	claims, err := m.ws.CloseClaimsHealed(time.Now())
	return closeClaimsNow{claims: claims, err: err}
}

// closeHoldOn is the one answer to "does a close hold this agent": the agent
// of this row key, in this tmux session and pane (each "" when unknown). The
// claim file is read for it unless snap is given.
func (m *Model) closeHoldOn(key, session, pane string, snap *closeClaimsNow) closeHold {
	for _, r := range m.closeRuns() {
		if key != "" && r.key == key ||
			pane != "" && (r.target.Pane == pane || r.newPane == pane) ||
			closeSame(r.name, session) || closeSame(r.target.Session, session) || closeSame(r.newName, session) {
			return closeHold{kind: closeHeldByRun, run: r}
		}
	}
	// An agent waiting for its turn in a project's close: the close will type
	// into it.
	if b := m.closeAll; b != nil && !b.confirm {
		for _, it := range b.items {
			if !it.done && it.run == nil &&
				(key != "" && it.key == key || pane != "" && it.target.Pane == pane || closeSame(it.target.Session, session)) {
				return closeHold{kind: closeHeldByQueue, item: it, batch: b}
			}
		}
	}
	if session == "" && pane == "" {
		return closeHold{}
	}
	if snap == nil {
		s := m.closeClaimsRead()
		snap = &s
	}
	if snap.err != nil {
		return closeHold{kind: closeHeldUnread, err: snap.err}
	}
	k := m.keeper()
	held := make(map[string]workspace.CloseClaim, len(snap.claims))
	for key, c := range snap.claims {
		if !k.isGivingBack(c.Token) {
			held[key] = c
		}
	}
	if c, ok := workspace.FindCloseClaim(held, session, pane); ok {
		return closeHold{kind: closeHeldByWindow, until: c.Until, own: ownCloseToken(c.Token)}
	}
	return closeHold{}
}

// closeHoldOnRow is closeHoldOn for a row key alone: the row's tmux session
// and pane are looked up in the list, so a lead's new row (its close is
// still greeting it) is held as well as its old one.
func (m *Model) closeHoldOnRow(key string) closeHold {
	session, pane := "", ""
	for _, x := range m.agents.RestartRows() {
		if x.Key == key {
			session, pane = x.TmuxName, x.Pane
			break
		}
	}
	return m.closeHoldOn(key, session, pane, nil)
}

// closeBusyOn says, in plain words, that a close holds the agent of this row
// key (another action on it is refused), "" when none does.
func (m *Model) closeBusyOn(key string) string {
	h := m.closeHoldOnRow(key)
	switch h.kind {
	case closeHeldByRun:
		return ":close of " + h.run.shown() + " is under way on that agent"
	case closeHeldByQueue:
		return common.CleanLine(h.item.name, 30) + " waits for its turn in the close of " + common.CleanLine(h.batch.project, 30)
	case closeHeldByWindow:
		return h.windowWhy()
	case closeHeldByNone, closeHeldUnread:
	}
	return ""
}

// windowWhy is the plain reason a claim in the file holds the agent.
func (h closeHold) windowWhy() string {
	if h.own {
		return "a close claim from this window is still on it (it clears by " + h.until.Local().Format("15:04") + ")"
	}
	return "it is being closed in another window" + closeClearsBy(h.until)
}

// closeHolds reports whether a close (this window's, an agent waiting its
// turn in a project's close, or another window's claim) holds the agent in
// this tmux session or pane: :autopilot refuses it.
func (m *Model) closeHolds(session, pane string) bool {
	return m.closeHoldOn("", session, pane, nil).holds()
}

// closeKeys are the row keys of the agents a close holds: every close under
// way, each agent a project's close has yet to finish and every listed row
// one of them holds under its new pane or name (the stale-brief nudge types
// into none of them).
func (m *Model) closeKeys() []string {
	var keys []string
	seen := map[string]bool{}
	add := func(k string) {
		if k != "" && !seen[k] {
			seen[k] = true
			keys = append(keys, k)
		}
	}
	for _, r := range m.closeRuns() {
		add(r.key)
	}
	if b := m.closeAll; b != nil && !b.confirm { // nothing is held before y
		for _, it := range b.items {
			if !it.done && it.run == nil {
				add(it.key)
			}
		}
	}
	snap := m.closeClaimsRead()
	for _, x := range m.agents.RestartRows() {
		if m.closeHoldOn(x.Key, x.TmuxName, x.Pane, &snap).holds() {
			add(x.Key)
		}
	}
	return keys
}
