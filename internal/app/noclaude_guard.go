package app

import (
	"strings"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

const claudeUnknownRefusal = "Claude Code wasn't found on PATH, so Arbor can't act on Claude agents until it is back"

var claudeActKeys = map[string]bool{"r": true, "a": true, "A": true, "w": true, "d": true, "b": true, "u": true, "P": true}

func claudeRow(row agentsview.Row) bool {
	if row.Remote != nil || row.Header {
		return false
	}
	if row.Worker || row.Session != nil {
		return true
	}
	runtime := row.RecordRuntime
	if runtime == "" {
		runtime = row.Runtime
	}
	return (row.NodeID != "" || row.TmuxName != "") && programs.ByRuntime(runtime).IsClaudeCode()
}

func (m *Model) claudeAmong(within func(agentsview.RestartRow) bool) bool {
	for _, row := range m.agents.RestartRows() {
		if within(row) && (row.Worker || programs.ByRuntime(row.Runtime).IsClaudeCode()) {
			return true
		}
	}
	return false
}

func (m *Model) claudeUnder(row agentsview.Row) bool {
	if row.Head {
		return row.Remote == nil && m.claudeAmong(func(r agentsview.RestartRow) bool { return r.ProjectID == row.ProjectID })
	}
	return claudeRow(row)
}

func (m *Model) claudeAtCursor() bool {
	row, ok := m.agents.CursorRow()
	return ok && m.claudeUnder(row)
}

func (m *Model) claudeNamed(name, word string) bool {
	key, why := m.agentNamed(name, word)
	return why == "" && m.claudeAmong(func(r agentsview.RestartRow) bool { return r.Key == key })
}

func (m *Model) claudeActedOn(what, arg string) bool {
	arg = strings.TrimSpace(arg)
	everyAgent := func(agentsview.RestartRow) bool { return true }
	switch what {
	case "R":
		return m.claudeAmong(func(r agentsview.RestartRow) bool { return !r.NodeRow })
	case ":restart":
		if arg != "" {
			return m.claudeNamed(arg, "restart")
		}
		if row, ok := m.headingUnderCursor(); ok {
			return m.claudeUnder(row)
		}
		return m.claudeAmong(everyAgent)
	case ":close":
		switch {
		case strings.EqualFold(arg, "off") || m.closeAll != nil || m.closing.phase != closeNone:
			return false
		case arg != "":
			return m.claudeNamed(arg, "close")
		}
		return m.claudeAtCursor()
	case ":autopilot":
		if strings.EqualFold(arg, "off") {
			return false
		}
		if st, err := m.autopilotStore().Load(); err != nil || st.Active() {
			return false
		}
		t, _, why := m.autopilotTarget()
		return why == "" && t.Kind().IsClaudeCode()
	case ":adopt":
		return m.claudeAtCursor()
	}
	return claudeActKeys[what] && m.claudeAtCursor()
}

func (m *Model) refuseOnUnknownClaude(what, arg string) bool {
	if !m.agents.ClaudeListUnknown() || m.rowGuardPasses(what) || !m.claudeActedOn(what, arg) {
		return false
	}
	m.notice = claudeUnknownRefusal
	return true
}

func (m *Model) refuseInboxOnUnknownClaude(key string) bool {
	if !m.agents.ClaudeListUnknown() {
		return false
	}
	switch key {
	case "r", "A", "p":
	default:
		return false
	}
	it, ok := m.inbox.Selected(m.inboxItems())
	if !ok || it.RowKey == "" || !m.claudeAmong(func(r agentsview.RestartRow) bool { return r.Key == it.RowKey }) {
		return false
	}
	m.notice = claudeUnknownRefusal
	return true
}
