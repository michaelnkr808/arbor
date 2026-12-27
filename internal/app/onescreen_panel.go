package app

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the panel of the one screen: what r, u, P, w, b, B, D and A
// open.
//
// The idea in plain words: those keys start something that has words to read
// and a question to answer (a reply box, "y merges, then stops the agent and
// removes its worktree", a diff, the numbered options). The old screens draw
// those in their right-hand pane. The one screen has no such pane, so it draws
// the very same text in a panel: over Arbor's whole pane while an agent is
// shown beside it (and Arbor widens its own tmux pane for the time, see
// tmuxdesk/sidebar_widen.go), in the welcome's place otherwise.
//
// The hard rule: a key that confirms (y, n, Enter on a question, the text of a
// reply box) does nothing until the panel it answers has been drawn. A frame
// may not have been drawn yet when two keys arrive close together, so the rule
// is kept by state, not by timing: oneDraw records what it drew (m.one.seen)
// and handleKey drops every key except Esc while what is open (onePanelID) is
// not what was last drawn.

// panelKind says which panel is open.
type panelKind int

const (
	panelNone    panelKind = iota
	panelTree              // the Tree's right pane: a fold, ship or pause summary, a branch question's header
	panelReply             // the reply box
	panelDetail            // the Agents view's right pane: numbered options (A), a diff (D), a Recent record
	panelOverlay           // a panel opened from : (Settings, Identities, usage; onescreen_overlay.go)
	panelReview            // a review's progress or findings (a review takes every key while it shows)
)

// onePanelKind is the panel that is open now, panelNone when none is.
func (m *Model) onePanelKind() panelKind {
	if m.oneOverlayOpen() {
		return panelOverlay
	}
	return m.listPanelKind()
}

func (m *Model) listPanelKind() panelKind {
	switch {
	case m.reviewPaneShowing():
		return panelReview
	case m.tv.AgentFoldOpen(), m.agents.PromptOpen() && m.agents.Prompt().Header != "":
		return panelTree // a fold, ship or pause pane (asking or working) comes before the shown pane
	case m.agents.ReplyOpen(), m.remote.open():
		return panelReply
	case m.agents.AnswerModeOn(), m.agents.AnswerAllOn(), m.agents.DiffShown(), m.oneRecordOpen():
		return panelDetail
	}
	return panelNone
}

// oneRecordOpen reports whether the record of a finished agent (Enter on a
// Recent row) is open: it is only open while the cursor stays on that record.
func (m *Model) oneRecordOpen() bool {
	if !m.one.record {
		return false
	}
	row, ok := m.agents.CursorRow()
	return ok && oneIsRecord(row)
}

// oneIsRecord reports whether a row is a record under the Recent heading.
func oneIsRecord(r agentsview.Row) bool { return r.ProjectID == agentsview.RecentKey && !r.Head }

// onePanelTitle is the panel's title in its border.
func (m *Model) onePanelTitle() string {
	switch {
	case m.one.overlay == ovBrief:
		if b := m.briefOf(m.one.briefProject, true); b != nil {
			return ui.OneBriefTitle(*b)
		}
		return "brief"
	case m.one.overlay == ovTeam:
		if t := m.teamOf(m.one.briefProject); t != nil {
			return ui.OneTeamTitle(*t)
		}
		return "team"
	case m.one.overlay == ovPipeline && m.oneOverlayOpen():
		if t := m.pipelineTitle(); t != "" {
			return t
		}
		return "pipeline"
	case m.oneOverlayOpen():
		return m.one.overlay.name()
	case m.reviewPaneShowing():
		return "review"
	case m.tv.AgentFoldOpen():
		return "confirm"
	case m.agents.PromptOpen():
		return "branch"
	case m.remote.open():
		return m.remoteTitle()
	case m.agents.ReplyOpen():
		return "reply"
	case m.agents.AnswerAllOn():
		return "answer all"
	case m.agents.AnswerModeOn():
		return "answer"
	case m.agents.DiffShown():
		// The diff's own state is part of the panel's name, so a key that
		// arrives before the notes or the note box is drawn is not taken.
		if s := m.agents.NotesPanelState(); s != "" {
			return "diff · " + s
		}
		return "diff"
	}
	return "record"
}

// onePanelText draws the panel's text, the same text the old screens draw in
// their right pane.
func (m *Model) onePanelText(width, height int) string {
	switch m.onePanelKind() {
	case panelOverlay:
		return m.oneOverlayText(width, height)
	case panelTree:
		return indentPanel(m.treeRightPane(max(1, width-1), height))
	case panelReview:
		pane, _ := m.reviewRightPane(max(1, width-1), height)
		return indentPanel(pane)
	case panelReply: // the box wraps its text at the panel's width (it grows to ui.ReplyBoxRows rows, then scrolls)
		if m.remote.open() {
			return indentPanel(strings.Join(m.remotePanelLines(max(1, width-1), height), "\n"))
		}
		if m.agents.ProjectReplyOpen() {
			return indentPanel(strings.Join(m.agents.ProjectReplyLines(max(1, width-1)), "\n"))
		}
		return indentPanel(strings.Join(m.agents.ReplyBoxLines(max(1, width-1)), "\n"))
	case panelDetail:
		if w := m.agents.AnswerAllLines(max(1, width-1), height); len(w) > 0 { // the offer to answer them all (answerall.go)
			return indentPanel(strings.Join(w, "\n"))
		}
		if m.agents.AnswerModeOn() { // the question in full, fitted, options always in sight
			if w := m.agents.WaitingPrompt(max(1, width-1), height); len(w) > 0 {
				return indentPanel(strings.Join(w, "\n"))
			}
		}
		return indentPanel(m.agents.Detail(max(1, width-1), height))
	case panelNone:
		// nothing open
	}
	return ""
}

// indentPanel puts one column of margin before every line of a panel's text,
// so it does not touch the border.
func indentPanel(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = " " + l
	}
	return strings.Join(lines, "\n")
}

// onePanelID names what the user has to look at before a confirming key may be
// accepted: the open panel and the questions asked on the bottom line. "" when
// there is nothing to look at. Typed text is not part of it (the box would
// change with every key); the words of a question are.
func (m *Model) onePanelID() string {
	var parts []string
	switch m.onePanelKind() {
	case panelTree:
		// A pane that only shows progress (after the y of a pause, fold, ship
		// or :restart) has nothing to answer: no key is held for it, so a ":"
		// typed right after the y opens the command line.
		if m.tv.ConfirmOpen() || m.agents.PromptOpen() {
			parts = append(parts, "tree", m.tv.ConfirmHint())
		}
		if p := m.agents.Prompt(); m.agents.PromptOpen() {
			parts = append(parts, p.Header)
		}
	case panelReview:
		parts = append(parts, "review")
	case panelReply:
		parts = append(parts, "reply")
	case panelDetail:
		parts = append(parts, "detail", m.onePanelTitle())
	case panelOverlay:
		parts = append(parts, "overlay", m.one.overlay.name())
	case panelNone:
		// the bottom-line questions below
	}
	if m.switcherOpen() {
		parts = append(parts, "projects")
	}
	if m.agents.PickerCameBack() {
		parts = append(parts, "picker-back")
	}
	if m.tv.StopPending() {
		parts = append(parts, "stop", m.keysPrompt())
	}
	if m.tv.RestorePending() {
		parts = append(parts, "restore", m.tv.RestorePrompt())
	}
	if m.agents.ProjectAskOn() {
		parts = append(parts, "reply-project", m.agents.ProjectAskQuestion(0))
	}
	if p := m.agents.Prompt(); m.agents.PromptOpen() && p.Stage.IsQuestion() {
		parts = append(parts, "question", p.Question)
	}
	return strings.Join(parts, "\x00")
}

// oneRecordSeen records that what is open (id) has just been drawn, and
// whether the user's own key brought it up (oneNoteCause), or it is Home,
// which asks nothing. Only what came up by itself is held for oneSeenFor.
func (m *Model) oneRecordSeen(id string) {
	m.one.seen, m.one.seenAt = id, m.oneNow()
	m.one.seenByKey = id == m.one.openedID || m.oneHomeAsksNothing()
	m.one.seenRead = id == m.one.openedID && m.one.openedRead
}

// oneNoteCause runs after every message: when what is open changed, it
// records whether the user brought it up. That is so only when the message
// was a key of theirs that was taken (not Esc, which only cancels), or the
// result of a check one of their keys started (oneAskedFor) with no other key
// typed since. Anything else (a fold or ship result, a poll) came up by itself.
func (m *Model) oneNoteCause(msg tea.Msg, before string) {
	_, isKey := msg.(tea.KeyMsg)
	after := m.onePanelID()
	switch open := m.tv.AgentFoldOpen(); {
	case !open:
		m.one.flowSeq = 0
	case isKey && !m.one.keyHeld && (!m.one.flowWas || after != before):
		// this key opened the pane, or answered it (u's first y): what the
		// pane asks next, with no key typed since, is the user's own
		m.one.flowSeq = m.one.keySeq
	}
	m.one.flowWas = m.tv.AgentFoldOpen()
	if after == before {
		return
	}
	key, isKey := msg.(tea.KeyMsg)
	switch {
	case isKey && !m.one.keyHeld && key.String() != "esc":
		m.one.openedID, m.one.openedRead = after, false
	case !isKey && m.oneAskedFor(msg):
		_, read := msg.(agentsview.PreviewMsg)
		m.one.openedID, m.one.openedRead = after, read
		m.one.readArrivals = m.one.arrivals
	default:
		m.one.openedID, m.one.openedRead = "", false
	}
}

// oneAskedFor reports whether msg is the answer to a check the user's last
// key started, to bring up a question or panel (the details of an inbox
// request, the where question of a start, the reply box after its look at
// the agent's screen, the read A waits for), with no key typed since.
func (m *Model) oneAskedFor(msg tea.Msg) bool {
	if m.one.flowSeq != 0 && m.one.flowSeq == m.one.keySeq && m.tv.AgentFoldOpen() && msgProject(msg) != "" {
		return true // a step of the pane the user's key opened, say the summary that brings up u's merge question
	}
	if r, ok := msg.(requestLoadedMsg); ok {
		return r.keySeq == m.one.keySeq
	}
	if l, ok := msg.(closeLookedMsg); ok {
		return l.keySeq == m.one.keySeq
	}
	if seq, ok := agentsview.AskedKeySeq(msg); ok {
		return seq == m.one.keySeq
	}
	return false
}

// oneKeyArrived counts every key that arrives, held or not: a check's answer
// counts as the user's only while no key has come since the one that asked.
func (m *Model) oneKeyArrived() {
	m.one.keySeq++
	m.one.keyHeld = false
	m.agents.SetKeySeq(m.one.keySeq)
}

// oneHomeAsksNothing reports whether Home is open with no question on it: its
// keys only open places, so none of them needs Home to have been read first.
func (m *Model) oneHomeAsksNothing() bool {
	p := m.agents.Prompt()
	return m.onePanelKind() == panelOverlay && m.one.overlay == ovHome && !m.switcherOpen() &&
		!m.tv.StopPending() && !m.tv.RestorePending() && !(m.agents.PromptOpen() && p.Stage.IsQuestion())
}

// oneHoldNotice is what Arbor says when it refuses a key for a panel that has
// just come up by itself: a refused key is never dropped silently.
const oneHoldNotice = "That key was not taken: this just came up. Read it, then press the key again"

// oneHold reports whether a key must be refused because what it would answer
// has not been drawn yet, or came up by itself this instant; a refused key
// says so on the bottom line. Esc always gets through: it only cancels.
func (m *Model) oneHold(msg tea.KeyMsg) bool {
	held := m.oneHeld(msg)
	m.one.keyHeld = held
	return held
}

func (m *Model) oneHeld(msg tea.KeyMsg) bool {
	key := msg.String()
	if m.view != common.ViewAgents && !m.oneOverlayView() || key == "esc" || key == "shift+up" || key == "shift+down" {
		return false // Esc only cancels, and scrolling is how a cut-off pane is read
	}
	if key == "tab" && m.agents.DiffShown() && !m.agents.NotesTakeKeys() && strings.HasPrefix(m.onePanelTitle(), "diff") {
		// Tab gives the keys to a diff open or opening for this row, drawn
		// or not: that panel ignores every key it does not know, so a Tab
		// before its draw answers nothing (agentsview/diff_notes.go).
		return false
	}
	id := m.onePanelID()
	switch {
	case id == "":
		return false
	case id != m.one.seen:
		m.notice = "That key was not taken: what it answers is not on screen yet. Press it again"
		return true // not drawn yet
	case (!m.one.seenByKey || m.one.seenRead && (!m.gate.quiet || m.one.arrivals != m.one.readArrivals+1)) && m.oneNow().Sub(m.one.seenAt) < oneSeenFor:
		m.notice = oneHoldNotice
		return true // came up by itself this instant: a key typed with it was meant for the screen before
	case m.one.cut && m.tv.ConfirmOpen():
		m.notice = "Scroll down (Shift+Down) or make the window taller to see all of it"
		return true // some of the pane is cut off; what y would do may be in the cut part
	}
	return false
}

// oneSync runs after every update: it forgets what was drawn once nothing is
// open (so the same panel opened again must be drawn again), and widens or
// restores Arbor's own tmux pane for the panel.
func (m *Model) oneSync() {
	// The shown agent went away without a key of this window (closed or
	// put back from another window): its "<key> back to the list" line no
	// longer says anything true.
	shownNow := m.agents.ShownPaneID()
	if m.one.shownWas != "" && shownNow == "" && (strings.HasSuffix(m.notice, listBackSuffix) || strings.HasSuffix(m.notice, pipelineBackSuffix)) {
		m.notice = ""
	}
	m.one.shownWas = shownNow
	id := m.onePanelID()
	if id == "" {
		m.one.seen = ""
	}
	// While an agent is shown Arbor's pane is the list: give it the list's share
	// of the window, once for each shown agent. It comes before the panel's
	// widening, so that restores to this share.
	if shown := m.agents.ShownPaneID(); shown == "" {
		m.one.sizedFor = ""
	} else if m.one.sizedFor != shown {
		if err := m.agents.SizePane(m.oneShare(), ui.OneMinListWidth); err != nil {
			m.notice = "Couldn't size Arbor's pane: " + common.CleanLine(err.Error(), 80)
		}
		m.one.sizedFor = shown // even on a failure: no retry on every key
	}
	// The project list draws its own box over the window; it gets the room a
	// panel gets.
	open := m.onePanelKind() != panelNone || m.switcherOpen()
	want := (m.view == common.ViewAgents || m.oneOverlayView()) && open && m.agents.IsShown()
	// widenFor is the shown pane Arbor was widened for. A letter that switches
	// to another agent puts the first back (tmuxdesk restores the width then),
	// so the pane id changing means the width must be asked for again.
	shown := m.agents.ShownPaneID()
	switch {
	case want && m.one.widenFor != shown:
		if err := m.agents.WidenPane(); err != nil {
			m.notice = "Couldn't widen Arbor's pane for the panel: " + common.CleanLine(err.Error(), 80)
		}
		m.one.widenFor = shown // even on a failure: no retry on every key
	case !want && m.one.widenFor != "":
		m.agents.RestorePane()
		m.one.widenFor = ""
	}
}

// oneAuthFor is how long Arbor trusts the size it was just given over a
// WindowSizeMsg that says otherwise, and the time after which it asks the
// terminal for its size once to settle.
const oneAuthFor = 300 * time.Millisecond

// oneSizeState is the size Arbor knows its pane was just given.
//
// The idea in plain words: tmux changes a pane's layout at once, but tells the
// program in it (Arbor) late. When the pane was resized in the last quarter of
// a second, tmux holds the pty's size and the resize signal back, and until
// they come Arbor is told the OLD size, and would draw a frame for it into a
// pane of another width: stripes of black and dark rows. Arbor itself made
// the layout change (opened an agent, switched, put back, sized the list), and
// the same tmux call read back the pane's size, so Arbor knows better than the
// signal does. For a third of a second it believes its own number and ignores
// a WindowSizeMsg that differs; then it asks the terminal once what it thinks.
type oneSizeState struct {
	w, h  int       // the size read back from tmux (0: none)
	until time.Time // after this the size is no longer trusted over a message
	seq   int       // which adoption this is, so an old timer does not end a new one
}

// oneSettleMsg is the timer of a trusted size ending.
type oneSettleMsg struct{ seq int }

// oneAdopt runs after every update. It takes the size tmux read back for the
// last layout change Arbor made (open, put-back, switch, Size, Widen,
// Restore; tmuxdesk TakeOwnSize), makes it Arbor's size at once, hands it to
// Bubbletea as a WindowSizeMsg (the renderer cuts every line to the width of
// the last size it was told, and it takes every message's size before Arbor
// sees it) and starts the moment in which it is the size to believe.
func (m *Model) oneAdopt() tea.Cmd {
	w, h, ok := m.agents.TakeOwnPaneSize()
	if !ok || w <= 0 || h <= 0 {
		return nil
	}
	changed := w != m.width || h != m.height
	if changed {
		m.width, m.height = w, h
	}
	m.one.size.seq++
	seq := m.one.size.seq
	m.one.size.w, m.one.size.h, m.one.size.until = w, h, m.oneNow().Add(oneAuthFor)
	settle := tea.Tick(oneAuthFor, func(time.Time) tea.Msg { return oneSettleMsg{seq: seq} })
	if !changed {
		return settle
	}
	return tea.Batch(settle, oneSendSize(w, h))
}

// oneSendSize is a command that sends Bubbletea a WindowSizeMsg.
func oneSendSize(w, h int) tea.Cmd {
	return func() tea.Msg { return tea.WindowSizeMsg{Width: w, Height: h} }
}

// oneSizeMsgIgnored is asked first for every WindowSizeMsg. While Arbor
// trusts the size it was just given, a message with other numbers is the old
// size tmux held back (or the one before it): it is not believed. The renderer
// has already taken it, so the trusted size is sent again to put it right, and
// the timer (oneSettle) asks the terminal for the real size when the moment is
// over.
func (m *Model) oneSizeMsgIgnored(msg tea.WindowSizeMsg) (bool, tea.Cmd) {
	s := m.one.size
	if s.w == 0 || !m.oneNow().Before(s.until) || msg.Width == s.w && msg.Height == s.h {
		return false, nil
	}
	return true, oneSendSize(s.w, s.h)
}

// oneSettle ends the moment of a trusted size (when the timer is the latest
// one) and asks the terminal for its size, once: anything that was ignored
// meanwhile is settled by the answer.
func (m *Model) oneSettle(msg oneSettleMsg) tea.Cmd {
	if msg.seq != m.one.size.seq || m.one.size.w == 0 {
		return nil
	}
	m.one.size = oneSizeState{seq: m.one.size.seq}
	return tea.WindowSize()
}

// oneDrawPanel is the panel argument of the screen: nil when nothing is open.
func (m *Model) oneDrawPanel() (func(w, h int) string, string) {
	if m.onePanelKind() == panelNone {
		if m.closeEndShows() {
			return m.closeEndText, ovCloseAll.name()
		}
		return nil, ""
	}
	return m.onePanelText, m.onePanelTitle()
}

// oneMarkDrawn records that a full-window overlay that draws itself (the
// project switcher) has been drawn, so its keys count from now
// the same way a panel's do.
func (m *Model) oneMarkDrawn() {
	if id := m.onePanelID(); id != m.one.seen {
		m.oneRecordSeen(id)
	}
	m.one.cut = false
}
