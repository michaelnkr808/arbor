package app

import (
	"github.com/michaelnkr808/arbor/internal/agentops"
	"github.com/michaelnkr808/arbor/internal/common"
)

// :restart and :close. A :restart (every agent, a project's, or one by name)
// leaves alone each agent a close holds: one whose close is under way here,
// one waiting its turn in a project's close (it is idle by design, and the
// close will type into it), and one another window's close has claimed. A
// restart would cut its /close off, or start it again under the close's
// feet. The close's own stop (StopLikeRestart) is not a :restart and is not
// held back.

// RestartHold is the Host's answer to :restart's plan (agentops
// restartHolder): why the agent of this row is left alone, "" when no close
// holds it.
func (h treeHost) RestartHold(r agentops.RestartRow) string {
	return h.m.closeRestartWhy(r.Key, r.TmuxName, r.Pane)
}

// closeRestartWhy says why :restart leaves the agent of this row key (in
// this tmux session and pane) alone because of a close, "" when no close
// holds it. Whether a close holds it is closeHoldOn's answer, the same as
// for every other check; this only words it for :restart.
func (m *Model) closeRestartWhy(key, session, pane string) string {
	h := m.closeHoldOn(key, session, pane, nil)
	switch h.kind {
	case closeHeldByRun:
		return "a :close is under way on it (:close off cancels it while it waits for /close)"
	case closeHeldByQueue:
		return "it waits for its turn in the close of " + common.CleanLine(h.batch.project, 30) + " (:close off stops starting more)"
	case closeHeldByWindow, closeHeldByNone, closeHeldUnread: // below: the closed-already case comes before another window's claim
	}
	// Closed already, as a new conversation under the same name (a new row
	// key), while the project's close goes on: held until the run ends, so
	// the plan says the close and not "no saved transcript yet". Only
	// :restart holds it (nothing is typed into it any more).
	if b := m.closeAll; b != nil && !b.confirm {
		for _, it := range b.items {
			if it.closed && closeSame(it.target.Session, session) {
				return "being closed: the close of " + common.CleanLine(b.project, 30) + " is under way (it is done with this one; :restart once it ends)"
			}
		}
	}
	if h.kind == closeHeldByWindow {
		return h.windowWhy()
	}
	if h.kind == closeHeldUnread { // :restart could stop an agent another window is closing
		return m.closeUnreadWhy(h.err)
	}
	return ""
}
