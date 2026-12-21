package app

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// handleKey routes a key press (routeKey) and then lets Home take Esc back
// (home.go): it notes before the key whether Esc has nothing else to do and
// whether the place Home opened is still the one open, and afterwards reopens Home when
// Esc closed that place.
func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.agents.NoteUserInput() // a start landing after this key does not take the cursor (agentsview pointAtStarted)
	m.agents.SetKeyPasted(m.keyPasted)
	esc := msg.String() == "esc"
	m.home.escFree = esc && m.escOpensHome()
	held := m.homeBeforeKey()
	onHome := m.one.overlay == ovHome && !m.helpOpen // the palette's line may be open over it
	pageBefore := m.pageOpen()
	countBefore, prefixBefore := m.motion.count, m.motion.prefix
	model, cmd := m.routeKey(msg)
	if countBefore != "" && m.motion.count == countBefore && m.motion.prefix == prefixBefore && !countDigit(msg.String(), true) {
		m.motion.count = ""
	}
	m.home.escFree = false
	if onHome && m.home.backTo == "" && m.one.overlay != ovHome && m.homePlaceOpen() {
		// A place opened while Home showed (its own key, such as ",", or a
		// palette word typed there) goes back to Home on Esc, as one picked
		// from the menu does.
		m.home.backTo, held = m.homePlaceID(), true
	}
	if back := m.homeAfterKey(esc, held); back != nil {
		cmd = tea.Batch(cmd, back)
	}
	if again := m.pageReshow(msg.String(), pageBefore); again != nil {
		cmd = tea.Batch(cmd, again)
	}
	return model, cmd
}

// routeKey routes a key press to whichever pane has focus. Ctrl+C is
// handled first because it quits from anywhere.
func (m *Model) routeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.agents.CheckSignInOffer(m.notice)
	m.notice, m.flowNote = "", ""
	m.settingsOnKey() // the startup notes have been seen
	if msg.String() == "ctrl+c" {
		return m.quit()
	}
	if m.heldKeyRefused(msg) { // the open project is held elsewhere: only keys that change nothing (projectlock.go)
		return m, nil
	}
	if m.oneLabelWait(msg) { // the second letter of a two-letter label, or the end of its wait (onescreen_keys.go)
		return m, nil
	}
	if m.oneHold(msg) { // nothing confirms what has not been drawn yet (onescreen_panel.go)
		return m, nil
	}
	if m.notesHoldFirst() { // keys held after a diff that had them went away: before any offer or question (agentsview/diff_notes.go)
		if lines, ok := shiftScrollLines(msg); ok {
			m.scrollRight(lines)
			return m, nil
		}
		cmd, _ := m.agents.HandleKey(msg)
		return m, cmd
	}
	if cmd, used := m.remoteBoxKey(msg); used {
		return m, cmd
	}
	if cmd, used := m.questionLineKey(msg); used {
		return m, cmd
	}
	if cmd, used := m.answerAllKey(msg); used { // y answers the other agents that show the same question; any other key drops it (answerall.go)
		return m, cmd
	}
	if cmd, used := m.projectAskKey(msg); used {
		return m, cmd
	}
	if cmd, used := m.closeKey(msg); used { // :close's y/n, and Esc while it waits (close.go)
		return m, cmd
	}
	if m.helpOpen {
		return m.handleHelpKey(msg)
	}
	if m.switcherOpen() {
		return m.handleSwitcherKey(msg)
	}
	if model, cmd, ok := m.agentsPickerKey(msg); ok {
		return model, cmd
	}
	if m.line.open() && m.reviewHasKeys() {
		return m, m.handleLineKey(msg)
	}
	if model, cmd, ok := m.reviewKey(msg); ok { // the review picker, run and findings take every key (review.go)
		return model, cmd
	}
	if cmd, used := m.oneOverlayKey(msg); used { // Esc closes the overlay panels (onescreen_overlay.go)
		return m, cmd
	}
	// Shift+Up and Shift+Down scroll the right pane from either pane. This sits
	// before the title prompt check so they also scroll while the prompt is
	// open, just as the wheel does.
	if lines, ok := shiftScrollLines(msg); ok {
		m.scrollRight(lines)
		return m, nil
	}
	if model, cmd, ok := m.agentsPromptKey(msg); ok {
		return model, cmd
	}
	// The "/" and ":" lines of vim mode take every key until Enter or Esc.
	if m.line.open() {
		return m, m.handleLineKey(msg)
	}
	return m.handleTreeKey(msg)
}

// notesHoldFirst reports whether the keys are held after a diff that had
// them went away, with no panel, key list, picker or typed line of the
// shell's open over the list (those keep their own keys; the hold applies
// when they close). The hold then takes every key before an offer or a
// question could: Esc only ends it.
func (m *Model) notesHoldFirst() bool {
	return m.agents.NotesHoldNotice() != "" && !m.helpOpen && !m.switcherOpen() && !m.agentPickerOpen() &&
		!m.reviewPickerOpen() && !m.reviewHasKeys() && (!m.oneOverlayOpen() || m.one.overlay == ovPipeline) && !m.line.open()
}

// handleTreeKey handles keys while the tree pane has focus.
func (m *Model) handleTreeKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// On another machine's row only moving, folding, s and Enter get through
	// (remote_guard.go), and r and A, which go to that machine (remote_act.go).
	if m.chordRefusedOnRemote(msg.String()) {
		return m, nil
	}
	if cmd, used := m.remoteActKey(msg); used {
		return m, cmd
	}
	if m.refuseOnRemote(msg.String()) || m.refuseOnUnknownClaude(msg.String(), "") {
		return m, nil
	}
	// Vim mode's motions come first (they do nothing when the setting is off).
	vimCmd, used := m.handleVimKey(msg)
	if used {
		return m, vimCmd
	}
	// A key vim mode did not use may still have started a timer (a digit).
	model, cmd := m.handleLeftPaneKey(msg)
	return model, tea.Batch(vimCmd, cmd)
}

func (m *Model) chordRefusedOnRemote(key string) bool {
	if !m.Vim() || m.motion.prefix == "" || m.motion.chordEnd(key) {
		return false
	}
	row, ok := m.agents.CursorRow()
	if !ok || row.Remote == nil {
		return false
	}
	m.motion.clear()
	if key != "esc" {
		m.notice = "That works on " + common.CleanLine(row.Remote.Machine, 30) + " itself."
	}
	return true
}

// nextUpKey is the key that jumps to the next agent that needs you (decision
// 104). Why W: no vim motion Arbor has uses it (j k gg G h l n N / : and
// Ctrl-d/u/l/h only); no view uses it (the Tree's keys are a b c d D n p P r
// R u w x y Y, the Agents view's are a A c d D m r R s v x z); and tmux
// reads only its prefix (C-b, C-a) and the key after it, never a bare W. It is
// also the first letter of "waiting".
const nextUpKey = "W"

// flipKey shows the agent that was beside Arbor before the one there now,
// like tmux's last-window (agentsview/agents_flip.go). The backtick is the key
// tmux users know for that, no view, vim motion or agent letter uses it, and
// tmux reads it only after its prefix.
const flipKey = "`"

// handleLeftPaneKey is the left pane's own keys: the view that is showing,
// the view numbers, and the one screen's own keys.
func (m *Model) handleLeftPaneKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// ? opens the key list of the view that is showing.
	if msg.String() == "?" && m.view != common.ViewSettings {
		cmd := m.pageMakeRoom("the key list") // the key list is a page (page.go)
		m.helpOpen, m.helpScroll = true, 0
		return m, cmd
	}
	// : opens the command palette in every view that is not typing text.
	if msg.String() == ":" && m.view != common.ViewSettings {
		m.openLine(common.LineCommand)
		return m, nil
	}
	// The other views take their own keys first.
	if cmd, used := m.handleLeftViewKey(msg); used {
		return m, cmd
	}
	// Esc closes the panel that is open (Settings, Identities).
	if msg.String() == "esc" && m.oneOverlayOpen() {
		m.closeOverlay()
		return m, nil
	}
	// Esc that nothing above used, on a list with nothing to close, clear,
	// cancel or put back, opens Home (home.go, escOpensHome).
	if msg.String() == "esc" && m.home.escFree {
		return m, m.openOverlay(ovHome)
	}
	// W is next up. It comes after the view's own keys so a question the view
	// is asking (remove it? a digit after A?) still gets the key. From any view
	// but Settings it jumps to the next agent that
	// needs you (agents_nextup.go in agentsview). Vim mode does not use W, and
	// no view or core flow does, so it works the same with vim on or off.
	if msg.String() == nextUpKey && m.oneOverlayView() && len(m.agents.NextUpRows()) == 0 {
		m.notice = "Nothing is waiting for you" // the page stays: there is nowhere to go
		return m, nil
	}
	if msg.String() == nextUpKey && (m.view != common.ViewSettings || m.oneOverlayView()) { // Settings as a page: W too
		m.closeOverlay() // the next agent is on the list, behind any panel
		m.agents.NextUp()
		if m.inbox.Open {
			m.inboxFollowAgents() // the inbox's cursor goes with it (inbox.go)
		}
		return m, nil
	}
	// The flip key works wherever W does.
	if msg.String() == flipKey && (m.view != common.ViewSettings || m.oneOverlayView()) {
		m.closeOverlay()
		return m, m.agents.FlipBack()
	}
	if msg.String() == hideListKey && (m.view != common.ViewSettings || m.oneOverlayView()) {
		m.hideList()
		return m, nil
	}
	// A key that used to do a rare action says where it went (palette.go).
	if m.movedKeyNotice(msg.String()) {
		return m, nil
	}
	// q quits; any other key that got this far does nothing.
	if msg.String() == "q" {
		return m.quitOrAsk() // asks first while closes are under way (close_quit.go)
	}
	return m, nil
}

// pointCursorAt puts the tree cursor on a node and unfolds whatever hides it,
// so the cursor is never on a row that is not drawn.
func (m *Model) pointCursorAt(id string) {
	m.tree.Reveal(id)
	m.cursorID = id
}

// pendingKeys is the vim mode text for the status bar (see motionState).
func (m *Model) pendingKeys() string {
	if !m.Vim() {
		return ""
	}
	return m.motion.pending(m.view)
}

// scrollStep is how many lines one wheel notch or Shift+arrow press scrolls.
const scrollStep = 3

// shiftScrollLines turns Shift+Up / Shift+Down into a scroll amount (negative
// is up). The bool is false for any other key.
func shiftScrollLines(msg tea.KeyMsg) (int, bool) {
	switch msg.String() {
	case "shift+up":
		return -scrollStep, true
	case "shift+down":
		return scrollStep, true
	}
	return 0, false
}

// handleMouse reacts to mouse events. A left click does what its key does
// (mouse.go). The wheel, over the right pane, scrolls it, whichever pane has
// keyboard focus. Nothing here changes focus.
func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Action == tea.MouseActionPress {
		m.agents.NoteUserInput()
	}
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		return m.mouseClick(msg.X, msg.Y)
	}
	if m.switcherOpen() || m.agentPickerOpen() || m.reviewPickerOpen() || !m.overChatPane(msg.X, msg.Y) {
		return nil
	}
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		m.scrollRight(-scrollStep)
	case tea.MouseButtonWheelDown:
		m.scrollRight(scrollStep)
	default:
		// only the wheel scrolls; clicks and other buttons are ignored here
	}
	return nil
}

// overChatPane reports whether the screen cell (x, y) is inside the right
// pane's box. It uses the real layout: the tree pane's box is its inner width
// plus 2 border columns, the right pane's box starts right after it, and the status
// bar is the last row of the window.
func (m *Model) overChatPane(x, y int) bool {
	treeW, _, _ := m.layout()
	return x >= treeW+2 && x < m.width && y >= 0 && y < m.height-1
}

// scrollRight scrolls whatever the right pane shows: a fold, ship or pause
// pane, the diff, or the Settings page.
func (m *Model) scrollRight(lines int) {
	if m.reviewScroll(lines) {
		return
	}
	switch m.view {
	case common.ViewSettings:
		m.settingsScroll(lines)
	case common.ViewAgents:
		if m.agents.AnswerAllOn() { // the offer to answer them all: its list of agents (answerall.go)
			m.agents.ScrollAnswerAll(lines)
			return
		}
		if kind := m.onePanelKind(); m.oneShowing() && kind == panelTree {
			m.treeScroll(lines) // a taller fold, ship or pause pane than the panel scrolls like the Tree's
			return
		}
		m.agentsScroll(lines)
	default:
		// no other view has a right pane to scroll
	}
}
