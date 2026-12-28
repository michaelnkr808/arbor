package agentsview

import "slices"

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

func (m *State) NeedsYouRows() []Row { return NeedYou(m.InboxRows()) }

func (m *State) PinnedRows() []Row {
	return slices.DeleteFunc(m.InboxRows(), func(r Row) bool { return !m.pinned(r) })
}

func (m *State) pinned(r Row) bool { return r.NeedsYou() && !m.underFold(r.ProjectID) }

func NeedYou(rows []Row) []Row {
	var out []Row
	for _, r := range rows {
		if r.NeedsYou() {
			out = append(out, r)
		}
	}
	return out
}

// PointIfListed puts the Agents cursor on the row with this key when the
// list shows it as it is (no project is unfolded for it), and reports
// whether it did. The inbox's j and k use it, so looking through the inbox
// never changes the list's folds.
func (m *State) PointIfListed(key string) bool {
	return key != "" && m.pointAt(key)
}

// PointAtAgent puts the Agents cursor on the row with this key the way W
// does: the row's project, every project it sits in and the workers line it is
// behind are opened first, so the cursor can rest on it. It reports whether the cursor is on that row now (false when no row has the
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
		m.openWorkersLineOf(r)
		m.PointAgentsAt(key)
		return m.agents.CursorKey == key
	}
	return false
}
