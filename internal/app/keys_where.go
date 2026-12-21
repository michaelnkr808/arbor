package app

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const keysLookEvery = 600 * time.Millisecond

type keysWatchState struct {
	pending bool
	gen     int
	notice  string
	pane    string
}

type keysLookMsg struct {
	gen      int
	onArbor  bool
	answered bool
}

func (m *Model) keysBackNotice() bool {
	return m.agents.ShownPaneID() != "" && (strings.HasSuffix(m.notice, listBackSuffix) || strings.HasSuffix(m.notice, pipelineBackSuffix))
}

func (m *Model) keysWatchKick() tea.Cmd {
	if m.one.keysWatch.pending || !m.keysBackNotice() {
		return nil
	}
	look := m.agents.KeysLook()
	if look == nil {
		return nil
	}
	w := &m.one.keysWatch
	w.pending = true
	w.gen++
	w.notice, w.pane = m.notice, m.agents.ShownPaneID()
	gen := w.gen
	return tea.Tick(keysLookEvery, func(time.Time) tea.Msg {
		on, ok := look()
		return keysLookMsg{gen: gen, onArbor: on, answered: ok}
	})
}

func (m *Model) keysLooked(msg keysLookMsg) tea.Cmd {
	w := &m.one.keysWatch
	if msg.gen != w.gen {
		return nil
	}
	w.pending = false
	if msg.answered && msg.onArbor && m.notice == w.notice && m.agents.ShownPaneID() == w.pane {
		m.notice = ""
		return nil
	}
	return m.keysWatchKick()
}
