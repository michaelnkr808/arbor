package agentsview

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

type readWait struct {
	On    bool
	Key   string
	Name  string
	Pane  string
	Shown string
	View  common.ViewKind
	Tag   string
	Fresh bool
	Drop  bool

	KeySeq int
}

func (m *State) CancelAnswerWait() { m.agents.Answer.Read = readWait{} }

func (m *State) TagAnswerWait(tag string) {
	if m.agents.Answer.Read.On {
		m.agents.Answer.Read.Tag = tag
	}
}

func (m *State) AnswerWaitTag() string { return m.agents.Answer.Read.Tag }

func (m *State) TagAnswerMode(tag string) {
	if m.agents.Answer.Mode.On {
		m.agents.Answer.Mode.Tag = tag
	}
}

func (m *State) AnswerModeFor() (key, tag string) {
	mode := m.agents.Answer.Mode
	return mode.Key, mode.Tag
}

func (m *State) CloseAnswerModeMoved() {
	m.agents.Answer.Mode = answerMode{}
	m.host.SetNotice("The choices closed because the highlight moved; nothing was pressed (A to look again)")
}

func (m *State) AnswerWaitShown() string { return common.CleanLine(m.agents.Answer.Read.Shown, 30) }

func (m *State) AnswerWaitKey() string { return m.agents.Answer.Read.Key }

func (m *State) AnswerWaiting() bool { return m.agents.Answer.Read.On }

func (m *State) waitForRead(fresh bool) (tea.Cmd, bool) {
	a := &m.agents
	row, ok := m.CursorRow()
	if !ok || row.TmuxName == "" || m.desk == nil || !m.desk.Available() || a.Stopped {
		return nil, false
	}
	t, why := m.answerTargetFor(row)
	if why != "" {
		return nil, false
	}
	if pre := a.Preview; !fresh && pre.Name == row.TmuxName && pre.Pane == t.Pane.PaneID {
		return nil, false
	}
	a.Answer.Read = readWait{On: true, Key: row.Key, Name: row.TmuxName, Pane: t.Pane.PaneID, Shown: t.shownName(), View: m.host.View(), Fresh: fresh, Drop: fresh && a.Preview.Busy, KeySeq: m.keySeq}
	m.host.SetNotice("Reading " + common.CleanLine(t.shownName(), 30) + "'s screen")
	return m.readForWait(), true
}

func (m *State) askedPreview() tea.Cmd {
	cmd := m.fetchPreview()
	if cmd == nil {
		return nil
	}
	seq := m.agents.Answer.Read.KeySeq
	return func() tea.Msg {
		msg := cmd()
		if pm, ok := msg.(PreviewMsg); ok {
			pm.asked, pm.keySeq = true, seq
			return pm
		}
		return msg
	}
}

func (m *State) readForWait() tea.Cmd {
	cmd := m.askedPreview()
	if cmd == nil && !m.agents.Preview.Busy {
		w := m.agents.Answer.Read
		m.agents.Answer.Read = readWait{}
		m.host.SetNotice("Can't read " + common.CleanLine(w.Shown, 30) + "'s screen from here")
	}
	return cmd
}

func (m *State) readWaitLost() string {
	w := m.agents.Answer.Read
	if w.View != m.host.View() || !m.rowsViewActive() {
		return "the view changed"
	}
	row, ok := m.CursorRow()
	if !ok || row.Key != w.Key || row.TmuxName != w.Name {
		return "the cursor moved to another agent"
	}
	if m.probeTarget().PaneID != w.Pane {
		return "its pane changed"
	}
	return ""
}

func (m *State) readWaitKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	w := m.agents.Answer.Read
	key := msg.String()
	name := common.CleanLine(w.Shown, 30)
	switch {
	case key == answerKeyName:
		m.host.SetNotice("Still reading " + name + "'s screen")
		return nil, true
	case len(key) == 1 && key[0] >= '1' && key[0] <= '9':
		m.host.SetNotice("Still reading " + name + "'s screen; nothing was pressed")
		return nil, true
	case key == "esc":
		m.agents.Answer.Read = readWait{}
		m.host.SetNotice("Stopped waiting for " + name + "'s screen")
		return nil, true
	}
	m.agents.Answer.Read = readWait{}
	return nil, false
}

func (m *State) afterPreview(msg PreviewMsg) tea.Cmd {
	a := &m.agents
	w := a.Answer.Read
	if !w.On {
		return nil
	}
	name := common.CleanLine(w.Shown, 30)
	if why := m.readWaitLost(); why != "" {
		a.Answer.Read = readWait{}
		m.host.SetNotice("Stopped waiting for " + name + "'s screen: " + why + " (A to look again)")
		return nil
	}
	if msg.Gen != a.Answer.Gen {
		return m.readForWait()
	}
	if msg.Name == w.Name && msg.Pane == w.Pane && msg.Err != nil {
		a.Answer.Read = readWait{}
		if PaneGone(msg.Err) {
			m.host.SetNotice(name + " has ended; nothing was typed")
			return nil
		}
		m.host.SetNotice("Could not read " + name + "'s screen: " + common.CleanLine(msg.Err.Error(), 100))
		return nil
	}
	if w.Drop {
		a.Answer.Read.Drop = false
		return m.readForWait()
	}
	if pre := a.Preview; pre.Name == w.Name && pre.Pane == w.Pane {
		a.Answer.Read = readWait{}
		return m.openAnswerMode(false, w.Tag)
	}
	return m.readForWait()
}
