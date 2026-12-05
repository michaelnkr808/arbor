package app

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file is the keys the one screen adds to the Agents view's own (labels,
// Enter, Space, Esc, W, A, r, D, c and a all work through the Agents view's
// handler, unchanged). They are the keys that used to exist only in the Tree
// view (b, B, u, P, w) and the list's own (the cursor, < and >).

// oneScreenKey gives a key to the one screen before the Agents view's handler.
// The bool is true when it used the key.
func (m *Model) oneScreenKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch msg.String() {
	case "j", "down":
		m.oneMove(1)
	case "k", "up":
		m.oneMove(-1)
	case ",":
		return m.openOverlay(ovSettings), true
	case homeOpenKey:
		// Home: what Arbor is, the keys to start with, every place (home.go).
		return m.openOverlay(ovHome), true
	case "e":
		// On a project heading that shows its brief, e edits it.
		if m.oneBrief() == nil {
			return nil, false
		}
		row, _ := m.agents.CursorRow()
		return m.editBrief(row.ProjectID), true
	case "s":
		m.oneToggleSummaries()
	case "<":
		m.oneResize(-2)
	case ">":
		m.oneResize(2)
	case "b", "u", "P", "w":
		return m.oneTreeAction(msg), true
	case "d":
		// Delete the agent after one y/n: end its process, forget it, keep its
		// worktree and branch (oneDelete below).
		return m.oneDelete(), true
	case "m":
		// File the agent under another project (agentsview/agents_filing.go).
		return m.agents.BeginFiling(), true
	case "R":
		// Restore every agent a restart stopped, after one y/n (agentops/restore.go).
		return m.beginRestore(), true
	case "tab":
		// The inbox, the second main view (inbox.go). A panel (a reply, a
		// question, a diff, a record) keeps Tab for itself: there it does what
		// it always did, which is nothing.
		if m.onePanelKind() != panelNone {
			return nil, false
		}
		return m.inboxOpen(), true
	case "enter":
		// Enter on a Recent record opens the record in a panel; the Agents
		// view only says "the record is on the right", which is not drawn here.
		row, ok := m.agents.CursorRow()
		if !ok || !oneIsRecord(row) {
			return nil, false
		}
		m.one.record = true
	case "esc":
		// Esc closes a record or a diff panel; otherwise it keeps its other
		// meaning (put the shown agent back).
		switch {
		case m.one.record:
			m.one.record = false
		case m.agents.DiffShown():
			m.agents.CloseDiff()
		default:
			return nil, false
		}
	default:
		// An agent's letter shows it (the Agents view does that); the cursor goes
		// onto its row first, so b, u, P and w then act on the agent you are
		// looking at and not on the row the cursor was left on.
		// A two-letter label moves the cursor on its second letter.
		if ui.IsLabelKey(msg.String()) && !m.agents.ReplyOpen() && !m.agents.PromptOpen() {
			m.oneCursorToLetter(m.agents.LabelTarget(msg.String()))
		}
		return nil, false
	}
	return nil, true
}

// oneLabelWait is the wait for the second letter of a two-letter label (O or
// I pressed while some agent's label starts with it; agentsview.LabelKey
// starts it). handleKey asks it first, for every key. A label key goes on to
// the label handlers, which finish the label, as long as the list is what
// takes the keys; any other key ends the wait and then does what it always
// does, except Esc, which only ends it. The bool is true when the key was used.
func (m *Model) oneLabelWait(msg tea.KeyMsg) bool {
	if m.agents.LabelWaiting() == "" {
		return false
	}
	key := msg.String()
	reach := m.oneLabelsReach()
	if ui.IsLabelKey(key) && reach {
		return false
	}
	m.agents.CancelLabelWait()
	if key == "esc" && reach {
		m.notice = "No label: the wait for its second letter is over"
		return true
	}
	return false
}

// oneLabelsReach reports whether a key would reach the list's label handlers
// now: the one screen shows and nothing that takes the keys first is open (a
// panel or Settings, the key list, a picker, the palette line, a
// prompt or question, the reply box, A's digit or z's second key).
func (m *Model) oneLabelsReach() bool {
	return m.oneShowing() && !m.oneOverlayOpen() && !m.helpOpen && !m.switcherOpen() &&
		!m.agentPickerOpen() && !m.reviewHasKeys() && !m.line.open() &&
		!m.agents.ReplyOpen() && !m.agents.PromptOpen() && !m.agents.AnswerModeOn() && !m.agents.FoldPrefixPending() &&
		!m.tv.ConfirmOpen() && !m.tv.StopPending() && !m.tv.RestorePending()
}

// oneCursorToLetter puts the cursor on the row of the agent that holds a
// label (its row under its project, not the pinned copy). It does nothing when
// no agent holds the label (or label is "").
func (m *Model) oneCursorToLetter(label string) {
	key := m.agents.KeyOfLabel(label)
	if key == "" {
		return
	}
	for _, l := range m.oneLines() {
		if l.selectable && !l.pinned && l.key == key {
			m.oneGo(l)
			return
		}
	}
}

// oneToggleSummaries (s) hides or shows every dim line under the agents, so the
// list can be one line per agent. The choice is saved as hide_summaries.
func (m *Model) oneToggleSummaries() {
	hide := !m.keys.Settings.HideSummaries
	if !m.saveSetting("Summaries", func(s *keys.Settings) { s.HideSummaries = hide }) {
		return
	}
	m.notice = "Summaries shown"
	if hide {
		m.notice = "Summaries hidden (s shows them)"
	}
}

// oneResize makes the list narrower or wider (< and >), by two percent of the
// window's width. With the welcome the list is redrawn at once. While an agent
// is shown Arbor's own tmux pane is resized (the list fills it). The share is
// saved as the list_width setting, so the next run starts with it.
func (m *Model) oneResize(by int) {
	if kind := m.onePanelKind(); m.one.widenFor != "" || kind != panelNone {
		m.notice = "Close the panel first; the list is wide while it is open"
		return
	}
	was := m.oneShare()
	m.one.pct = min(max(was+by, keys.MinListWidth), keys.MaxListWidth)
	if m.one.pct == was {
		m.notice = "The list can't go " + map[bool]string{true: "wider", false: "narrower"}[by > 0] + " than that"
		return
	}
	if m.agents.IsShown() {
		if err := m.agents.SizePane(m.one.pct, ui.OneMinListWidth); err != nil {
			m.notice = "Couldn't resize Arbor's pane: " + common.CleanLine(err.Error(), 80)
			return
		}
	}
	pct := m.one.pct
	m.saveSetting("List width", func(s *keys.Settings) { s.ListWidth = pct })
	m.notice = "List width " + strconv.Itoa(pct) + "% (saved)"
}

// oneNodeFor is the id of the node of an agent in the tree of the project the
// engine of the keys works on (keyStore), "" when that tree has none (one the
// Tree has not mirrored yet). It follows the mirror's own rule
// (agentops.SyncClaudeNodes): a folded or killed node is only a record and is
// never matched, and the tree's own order (parents first, then creation order)
// makes the answer the same every time when two nodes share a key.
func (m *Model) oneNodeFor(key string) string {
	s := m.keyStore()
	if project, id, ok := agentsview.NodeRowOf(key); ok { // a paused agent's row, or one a restart stopped (agentsview arborRows)
		if n := s.tree.Get(id); project == s.proj.ID && n != nil && n.Type.IsAgent() && (n.Paused || n.StoppedByRestart) {
			return id
		}
		return ""
	}
	// A listed row is a running process: its record is the one the tracking
	// rule binds to that process (tracking.go), never another process's (a
	// hand copy of its conversation, a paused record under the same key).
	if id, ok := strings.CutPrefix(key, "claude:"); ok {
		if n := m.trackedNode(s.proj.ID, id); n != nil {
			return n.ID
		}
	}
	// An agent Arbor just started again (:restart, w, R) is known by its
	// tmux name until the next poll; its row already has the listing's key.
	return m.tv.StartedAgainNode(key)
}

// oneDelete is d on the selected row: delete the agent after one y/n. The
// Agents view decides what the row is and says why not when d has nothing to
// do (agentsview/agents_delete.go). Every agent is a node, and the Tree ends it
// (agentops/deleteagent.go), in the agent's own project, the way b, u, P and w
// do it (oneOnAgent).
func (m *Model) oneDelete() tea.Cmd {
	aim, row := m.agents.DeleteTarget()
	switch aim {
	case agentsview.DeleteNode:
		var cmd tea.Cmd
		m.oneOnAgent(row, "d", func() { cmd = m.tv.BeginDeleteAgent() })
		return cmd
	case agentsview.DeleteNothing:
		// DeleteTarget said why in the notice
	}
	return nil
}

// oneTreeAction is b, u, P or w on the selected agent: branch it, fold it,
// ship it, or pause or resume it (agentops). Those actions work on the agent's
// node, in its own project (oneOnAgent); every refusal and prompt is the
// action's own.
func (m *Model) oneTreeAction(msg tea.KeyMsg) tea.Cmd {
	row, ok := m.agents.CursorRow()
	if !ok || !oneIsAgent(row) {
		m.notice = "Move onto an agent first"
		return nil
	}
	var cmd tea.Cmd
	m.oneOnAgent(row, msg.String(), func() {
		switch msg.String() {
		case "b": // straight to the agent branch question (agentsview/agents_branch.go)
			cmd = m.tv.BeginAgentBranch()
		case "u": // fold the agent's branch back into its parent (agentops/agentfold.go)
			cmd = m.tv.StartFold()
		case "P": // commit, push and open a pull request for the agent's worktree branch (agentops/ship.go)
			cmd = m.tv.BeginShip()
		case "w": // pause the agent (after y/n), or resume a paused one (agentops/ship.go)
			cmd = m.tv.PauseOrResume()
		}
	})
	return cmd
}

// oneOnAgent runs act with the engine of the keys working on the project of an
// agent row (keysIn: under that project's lock, the open project unchanged)
// and pointed at the agent's node there. Another project's agent shows on the
// same screen, so the owner never has to know which project is open. It says
// plainly why nothing happened when :close is closing that agent, when the
// project can't be locked now, or when the agent has no node there.
func (m *Model) oneOnAgent(row agentsview.Row, what string, act func()) {
	if why := m.closeBusyOn(row.Key); why != "" {
		m.notice = why + ", so " + what + " did nothing (:close off stops it while it waits)"
		return
	}
	why := m.keysIn(m.rowProject(row), func() {
		id := m.oneNodeFor(row.Key)
		if listID, ok := strings.CutPrefix(row.Key, "claude:"); id == "" && ok && m.trackIndex().Undecided(listID) {
			// The rule can't tell this listing's process yet (ps gave no
			// clean answer): no key acts on it until a poll reads it.
			m.notice = tracking.UnknownIdentityWords + "; " + what + " did nothing"
			return
		}
		if id == "" {
			m.notice = "Arbor has no record of that agent in " + m.keyStore().proj.Name + ", so " + what + " has nothing to act on"
			return
		}
		if !m.pointKeysAt(id) { // the Tree cursor falls back to an ancestor when a node is not drawn
			m.notice = "Couldn't point the Tree at that agent, so " + what + " did nothing"
			return
		}
		act()
	})
	if why != "" {
		m.notice = why + ", so " + what + " did nothing"
	}
}
