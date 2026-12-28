package agentsview

import "context"

// This file is the little the one-screen list needs to read
// from the Agents view. The one screen composes a new view over this state, so
// everything here is a read-only accessor; no behaviour of the Agents view
// changes.

// HintContext names the kind of row under the cursor, in the key table's hint
// contexts (ui.HintAgents*). The one-screen bottom line picks its keys by it.
func (m *State) HintContext() string { return m.hintContext() }

// LastOf is the last message an agent sent, by row key, as the poll read it
// from its conversation file ("" when unknown). The one screen shows a line of
// it under the selected row.
func (m *State) LastOf(key string) string { return m.agents.Last[key] }

// IsShown reports whether an agent's pane is beside Arbor right now (v, Enter
// or a letter put it there). The one screen then draws only its list: the
// right-hand side of the terminal is that agent's own tmux pane.
func (m *State) IsShown() bool {
	return m.anyShown()
}

// KeyOfLabel is the row key of the agent that holds a letter, "" when none does.
func (m *State) KeyOfLabel(letter string) string {
	m.syncLabels()
	return m.keyOfLabel(letter)
}

// SetCursorKey puts the Agents cursor on the row with this key, wherever the
// row is in the list. An agent that needs you can be behind a closed
// workers line: the cursor then rests on its pinned row and nothing is opened.
// It does nothing for any other row that is not listed.
func (m *State) SetCursorKey(key string) {
	if m.PointIfListed(key) {
		return
	}
	for _, r := range m.PinnedRows() {
		if r.Key == key {
			m.agents.CursorKey, m.agents.hiddenKey = key, key
			return
		}
	}
}

func (m *State) hiddenCursorRow() (Row, bool) {
	key := m.agents.CursorKey
	if key == "" || key != m.agents.hiddenKey {
		return Row{}, false
	}
	for _, r := range m.InboxRows() {
		if r.Key == key {
			return r, r.NeedsYou() && !m.underFold(r.ProjectID) || m.PointAtAgent(key)
		}
	}
	return Row{}, false
}

// WidenPane and RestorePane make Arbor's own tmux pane wider while the one
// screen shows a panel, and put the width back. They do nothing without a live
// view or when no agent is shown.
func (m *State) WidenPane() error {
	if m.sidebar == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	return m.sidebar.Widen(ctx)
}

// SizePane makes Arbor's own tmux pane percent of the window's width while an
// agent is shown (the list's width on the one screen).
func (m *State) SizePane(percent, minCols int) error {
	if m.sidebar == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	return m.sidebar.Size(ctx, percent, minCols)
}

// RestorePane gives Arbor's pane the width it had before WidenPane.
func (m *State) RestorePane() error {
	if m.sidebar == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	return m.sidebar.Restore(ctx)
}

func (m *State) KeysLook() func() (onArbor, ok bool) {
	s, can := m.sidebar.(interface {
		ArborHasKeys(ctx context.Context) (bool, error)
	})
	if !can || m.ShownPaneID() == "" {
		return nil
	}
	return func() (bool, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
		defer cancel()
		on, err := s.ArborHasKeys(ctx)
		return on, err == nil
	}
}

// ShownPaneID is the id of the tmux pane shown beside Arbor, "" when none is.
func (m *State) ShownPaneID() string {
	if m.sidebar == nil {
		return ""
	}
	for pane := range m.sidebar.Origins() {
		return pane
	}
	return ""
}

// CloseDiff turns the diff pane off (Esc on the one screen).
func (m *State) CloseDiff() { m.agents.Diff = diffState{} }

// RestoreSize gives Arbor's pane the width it had before SizePane, at once
// (turning ui off while an agent is shown).
func (m *State) RestoreSize() error {
	if m.sidebar == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	return m.sidebar.RestoreSize(ctx)
}
