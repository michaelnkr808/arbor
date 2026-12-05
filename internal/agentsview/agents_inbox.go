package agentsview

// This file is the little the inbox (internal/inboxview, wired in
// internal/app/inbox.go) needs from the Agents view. The inbox never decides
// who needs you: it reads the rows, and the app applies the list's own test to
// them. It never acts on an agent either: it puts the cursor on the agent's
// row, and the list's own keys (Enter, r, A) run from there with all their
// checks.

// InboxRows are the rows with every project open (folds are ignored), the
// way W reads them, so an agent that needs you in a folded project is still
// in the inbox.
func (m *State) InboxRows() []Row { return m.agentRowsWith(false) }

// PointIfListed puts the Agents cursor on the row with this key when the
// list shows it as it is (no project is unfolded for it), and reports
// whether it did. The inbox's j and k use it, so looking through the inbox
// never changes the list's folds.
func (m *State) PointIfListed(key string) bool {
	if key == "" {
		return false
	}
	m.PointAgentsAt(key)
	return m.agents.CursorKey == key
}

// ScreenReadFor reports whether the screen the list reads a numbered prompt
// from (for A) is the one of the agent with this row key.
func (m *State) ScreenReadFor(key string) bool {
	row, ok := m.CursorRow()
	return ok && row.Key == key && row.TmuxName != "" && m.agents.Preview.Name == row.TmuxName
}

// PointAtAgent puts the Agents cursor on the row with this key the way W
// does: the row's project is unfolded first, so the cursor can rest on it. It
// reports whether the cursor is on that row now (false when no row has the
// key).
func (m *State) PointAtAgent(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range m.agentRowsWith(false) {
		if r.Key != key {
			continue
		}
		m.setFolded(r.ProjectID, false)
		m.PointAgentsAt(key)
		return m.agents.CursorKey == key
	}
	return false
}
