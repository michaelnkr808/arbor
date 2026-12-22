package app

import (
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestAPastedEnterBehindAKeyArborWasSlowOnNeverRunsTheLine(t *testing.T) {
	bs := tea.KeyMsg{Type: tea.KeyBackspace}
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	for _, typedAlone := range []bool{false, true} {
		s := newCloseEnv(t)
		s.m.letterHold = true
		s.m.View()
		runReads(s.m, [][]tea.KeyMsg{{burst(":ab"), bs, bs, bs}})
		_, c := s.m.Update(keyMsg("c"))
		cmds := []tea.Cmd{c}
		if typedAlone {
			s.m.View()
			time.Sleep(3 * burstGap)
		} else {
			time.Sleep(3 * burstGap)
			s.m.View()
		}
		_, c = s.m.Update(enter)
		s.m.View()
		cmds = append(cmds, c)
		for _, c := range cmds {
			for _, next := range feed(s.m, c) {
				feed(s.m, next)
			}
		}
		if typedAlone && !s.m.closeAsking() {
			t.Errorf("an Enter typed well after the screen was drawn did not run the line: line %v %q, notice %q", s.m.line.open(), s.m.line.text, s.m.notice)
		}
		if !typedAlone && (s.m.closeAsking() || !s.m.line.open() || s.m.line.text != "c") {
			t.Errorf("the paste's Enter, waiting while Arbor was slow on the key before it, ran the line: question %v, line %v %q, notice %q", s.m.closeAsking(), s.m.line.open(), s.m.line.text, s.m.notice)
		}
	}
}
