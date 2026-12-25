package app

import (
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Who needs you, from outside Arbor (waiting.go in this package, cmd/arbor's
// waiting.go and next.go).
//
// The idea in plain words: Arbor leaves a small note in its home saying how
// many agents need you, so a tmux status line can show it from any window.
// And Arbor looks for a second note every fraction of a second: "jump to the
// next one" (what `arbor next` leaves). Nothing is typed into any pane: the
// request arrives as a file, and Arbor does with it what W does. If a reply
// box, a prompt or the Settings page is open, Arbor leaves it alone and only
// says in the notice line that someone is waiting.

const (
	// waitTickEvery is how often Arbor looks for a jump request.
	waitTickEvery = 300 * time.Millisecond
	// waitRewriteEvery is the longest the status note goes without being
	// rewritten, polls or not (so it never looks stale while Arbor runs).
	waitRewriteEvery = 5 * time.Second
)

// waitTickMsg is one look for a jump request.
type waitTickMsg struct{ idle bool }

// waitingState is what Arbor remembers about the two notes.
type waitingState struct {
	now     func() time.Time // the clock; tests replace it
	wroteAt time.Time        // when the status note was last written
	last    workspace.Waiting
}

func (m *Model) waitClock() time.Time {
	if m.wait.now != nil {
		return m.wait.now()
	}
	return time.Now()
}

// waitStart starts the looks for a jump request.
func (m *Model) waitStart() tea.Cmd {
	home, pane, due := m.ws.Home(), m.agents.ShownPaneID(), m.wait.wroteAt.Add(waitRewriteEvery)
	if at, ok := m.updateDue(); ok && at.Before(due) {
		due = at
	}
	return tea.Tick(waitTickEvery, func(now time.Time) tea.Msg {
		return waitTickMsg{idle: now.Before(due) && !waitRequestFor(home, pane) && !remoteCloseWaiting(home) && !remoteStartWaiting(home)}
	})
}

// waitTick is one look: take a jump request if there is one, take a put-back
// request for the agent shown beside Arbor (putback_request.go), keep the
// status note from going stale, and ask for the next look.
func (m *Model) waitTick() tea.Cmd {
	now := m.waitClock()
	var jump tea.Cmd
	if workspace.TakeNextRequest(m.ws.Home(), now) {
		jump = m.waitJump()
	}
	putBack := m.putBackLook(now) // another computer opened the agent shown here (putback_request.go)
	closeReq := m.remoteCloseLook(now)
	startReq := m.remoteStartLook(now)
	if now.Sub(m.wait.wroteAt) >= waitRewriteEvery {
		m.waitWrite()
		sweepPutBackRequests(m.ws.Home(), now)
		sweepRemoteStarts(m.ws.Home(), now)
	}
	return tea.Batch(m.waitStart(), jump, putBack, closeReq, startReq, m.updateTick(now))
}

// waitingCounts is how many need you (the local rows the "needs you" section
// pins, and the requests that wait for an answer), how many agents only look like they asked a question (the guess W
// also visits, never counted twice) and how many are working.
func (m *Model) waitingCounts() (need, asked, working int) {
	for _, r := range m.agents.NextUpRows() {
		switch {
		case r.Remote != nil: // another computer's agents are not this one's to count
		case oneNeedsYou(r):
			need++
		default:
			asked++
		}
	}
	for _, r := range m.agents.AgentRows() {
		if r.Remote == nil && oneIsAgent(r) && !r.Worker && !r.Dim && !r.Warn && r.Rank == agentsview.RankWorking {
			working++
		}
	}
	return need + len(m.inbox.Requests), asked, working
}

// waitWrite saves the status note. A failed write is ignored: the note only
// feeds a status line, and the next write tries again.
func (m *Model) waitWrite() {
	now := m.waitClock()
	need, asked, working := m.waitingCounts()
	w := workspace.Waiting{WrittenAt: now, Need: need, Asked: asked, Working: working, Pane: os.Getenv("TMUX_PANE")}
	if workspace.WriteWaiting(m.ws.Home(), w) == nil {
		m.wait.wroteAt, m.wait.last = now, w
	}
}

// waitingAfter runs after every message: a finished agents poll rewrites the
// status note.
func (m *Model) waitingAfter(msg tea.Msg) {
	if _, ok := msg.(agentsview.ClaudePollMsg); ok {
		m.waitWrite()
	}
}

// waitClear removes the status note when Arbor quits cleanly.
func (m *Model) waitClear() {
	_ = workspace.ClearWaiting(m.ws.Home())
}

// waitBusy reports whether something is open that takes typed text or an
// answer, so a jump must not move anything under the owner's hands.
func (m *Model) waitBusy() bool {
	return m.view == common.ViewSettings || m.oneOverlayOpen() || m.line.open() ||
		m.helpOpen || m.switcherOpen() || m.agents.ReplyOpen() || m.agents.PromptOpen() ||
		m.agents.FilingOpen() || m.agents.PickerOpen() || m.reviewHasKeys() ||
		m.tv.RestorePending() || m.tv.StopPending() || m.tv.ConfirmOpen()
}

// waitJump does what W does, or only says that someone is waiting when a box
// is open.
func (m *Model) waitJump() tea.Cmd {
	if m.waitBusy() {
		if len(m.agents.NextUpRows())+len(m.inbox.Requests) == 0 { // W would say the same
			m.notice = "Nothing is waiting for you"
		} else {
			m.notice = "Someone is waiting for you (finish what is open, then press " + nextUpKey + ")"
		}
		return nil
	}
	m.closeOverlay()
	return m.nextUp()
}
