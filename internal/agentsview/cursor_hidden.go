package agentsview

import (
	"slices"
	"time"
)

type hiddenCursor struct {
	row    Row
	parent string
}

func (m *State) hideCursor(rows []Row, r Row) {
	a := &m.agents
	a.cursorAgent, a.cursorAgentKey = m.rememberAgent(r, a.cursorAgent, a.cursorAgentKey), r.Key
	a.hidden = hiddenCursor{row: r}
	if parent, _, ok := m.workersLineParent(rows, r); ok {
		a.hidden.parent = parent.Key
	}
}

func (m *State) SettleCursor() {
	a := &m.agents
	was := a.hidden
	if was.row.Key == "" {
		return
	}
	if was.row.Key != a.CursorKey {
		a.hidden = hiddenCursor{}
		return
	}
	all := m.InboxRows()
	i := slices.IndexFunc(all, func(r Row) bool { return r.Key == a.CursorKey })
	if i < 0 {
		i = m.followRunning(all, a.cursorAgent)
	}
	a.hidden = hiddenCursor{}
	if i < 0 {
		rows := m.AgentRows()
		if e := m.endedRow(rows, a.cursorAgent); e >= 0 {
			a.Cursor, a.CursorKey = e, rows[e].Key
			return
		}
		m.jumpToCover(was)
		return
	}
	r := all[i]
	if m.PointIfListed(r.Key) {
		m.CursorIndex(m.AgentRows())
		return
	}
	if m.pinned(r) {
		a.CursorKey = r.Key
		m.hideCursor(all, r)
		return
	}
	was.row = r
	if parent, _, ok := m.workersLineParent(all, r); ok {
		was.parent = parent.Key
	}
	m.jumpToCover(was)
}

func (m *State) jumpToCover(h hiddenCursor) {
	if m.pointAtCover(h) {
		a := &m.agents
		a.startJumped, a.startShownAt, a.jumpedTo = true, time.Time{}, a.CursorKey
	}
}

func (m *State) pointAtCover(h hiddenCursor) bool {
	if m.PointIfListed(arborWorkersKey(h.parent)) || m.PointIfListed(h.parent) {
		return true
	}
	for _, id := range append([]string{h.row.ProjectID}, m.ancestorsOf(h.row.ProjectID)...) {
		if m.PointIfListed("head:" + id) {
			return true
		}
	}
	return false
}

func (m *State) hiddenPlace(rows []Row, key string) int {
	h := m.agents.hidden
	if h.row.Key != key {
		return -1
	}
	at := slices.IndexFunc(rows, func(r Row) bool { return r.Key == arborWorkersKey(h.parent) })
	if at < 0 {
		at = slices.IndexFunc(rows, func(r Row) bool { return r.Head && r.ProjectID == h.row.ProjectID })
	}
	return at
}
