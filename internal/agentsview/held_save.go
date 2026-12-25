package agentsview

import (
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

type heldSave struct {
	once sync.Once
	done chan struct{}
	run  func() heldMsg
	res  heldMsg
	who  answerTarget
	text string
}

func (s *heldSave) do() heldMsg {
	s.once.Do(func() {
		s.res = s.run()
		s.res.save = s
		close(s.done)
	})
	<-s.done
	return s.res
}

func (s *heldSave) unsaved() (text string, going bool) {
	select {
	case <-s.done:
	default:
		return s.text, true
	}
	if s.res.err == nil && !s.res.gone && !s.res.clash {
		return "", false
	}
	return s.res.text, false
}

func (m *State) trackSave(e workspace.HeldMessage, who answerTarget, run func() heldMsg) tea.Cmd {
	h := &m.agents.Answer.Held
	s := &heldSave{done: make(chan struct{}), run: run, who: who, text: e.Text}
	h.saves = append(h.saves, s)
	return func() tea.Msg { return s.do() }
}

func (m *State) saveTaken(msg heldMsg) {
	h := &m.agents.Answer.Held
	for i, s := range h.saves {
		if s == msg.save {
			h.saves = append(h.saves[:i:i], h.saves[i+1:]...)
			return
		}
	}
}

func (m *State) SettleHolds(limit time.Duration) {
	late := time.After(limit)
	for _, s := range m.agents.Answer.Held.saves {
		go s.do()
		select {
		case <-s.done:
		case <-late:
			return
		}
	}
}

func (m *State) noteIsHeld(owner string, id int) bool {
	s := m.agents.Notes.sending
	if s == nil || !s.Held || s.Owner != owner || !s.IDs[id] {
		return false
	}
	for _, save := range m.agents.Answer.Held.saves {
		if save.text == s.Text && save.who.Name == s.Who.Name {
			text, going := save.unsaved()
			return !going && strings.TrimSpace(text) == ""
		}
	}
	return false
}
