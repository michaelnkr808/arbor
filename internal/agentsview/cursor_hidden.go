package agentsview

import (
	"slices"
	"time"
)

type hiddenCursor struct {
	row    Row
	parent string
}

type lostCursor struct {
	key    string
	agent  cursorAgentID
	inputs int
}

func (m *State) hideCursor(rows []Row, r Row) {
	a := &m.agents
	a.cursorAgent, a.cursorAgentKey = m.rememberAgent(r, a.cursorAgent, a.cursorAgentKey), r.Key
	a.hidden = hiddenCursor{row: r}
	if parent, _, ok := m.workersLineParent(rows, r); ok {
		a.hidden.parent = parent.Key
	}
}

func (m *State) SettleCursor(busy bool) {
	a := &m.agents
	was := a.hidden
	if was.row.Key == "" {
		m.backToLost()
		return
	}
	a.lost = lostCursor{}
	if was.row.Key != a.CursorKey {
		a.hidden = hiddenCursor{}
		return
	}
	all := m.InboxRows()
	i := m.agentAmong(all, a.CursorKey, a.cursorAgent)
	a.hidden = hiddenCursor{}
	if i < 0 {
		rows := m.AgentRows()
		if e := m.endedRow(rows, a.cursorAgent); e >= 0 {
			a.Cursor, a.CursorKey = e, rows[e].Key
			return
		}
		lost := lostCursor{key: a.CursorKey, agent: a.cursorAgent, inputs: a.inputs}
		m.jumpToCover(was)
		a.lost = lost
		return
	}
	r := all[i]
	if m.PointIfListed(r.Key) {
		m.CursorIndex(m.AgentRows())
		return
	}
	if busy || m.pinned(r) {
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
		m.cursorMoved()
	}
}

func (m *State) cursorMoved() {
	a := &m.agents
	a.startJumped, a.startShownAt, a.jumpedTo = true, time.Time{}, a.CursorKey
}

func (m *State) agentAmong(rows []Row, key string, id cursorAgentID) int {
	if i := slices.IndexFunc(rows, func(r Row) bool { return r.Key == key }); i >= 0 {
		return i
	}
	return m.followRunning(rows, id)
}

func (m *State) backToLost() {
	a := &m.agents
	was := a.lost
	if was.key == "" {
		return
	}
	if a.CursorKey != a.jumpedTo || a.inputs != was.inputs {
		a.lost = lostCursor{}
		return
	}
	rows := m.InboxRows()
	i := m.agentAmong(rows, was.key, was.agent)
	if i < 0 {
		return
	}
	a.lost = lostCursor{}
	m.SetCursorKey(rows[i].Key)
	if a.CursorKey == rows[i].Key {
		m.cursorMoved()
	}
}

func (m *State) hiddenCursorJumped(key string) string {
	a := &m.agents
	what := map[string]string{"enter": "Enter", " ": "Space", answerKeyName: answerKeyName}[key]
	if what == "" || a.jumpedTo == "" || a.Answer.Reply.Open || a.Answer.Mode.On {
		return ""
	}
	return m.CursorJumped(what)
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
