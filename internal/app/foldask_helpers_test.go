package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// foldToMerge is u on the cursor's agent, y on its first question ("Fold
// X into Y?") once drawn, and the fold's steps until its merge question (or
// until nothing more comes), the way the owner starts a fold.
func foldToMerge(m *Model) {
	_, cmd := m.Update(keyMsg("u"))
	cmds := []tea.Cmd{cmd}
	answered := false
	for steps := 0; steps < 100 && !strings.Contains(m.tv.ConfirmHint(), "Merge"); steps++ {
		if !answered && m.tv.ConfirmOpen() && strings.HasPrefix(m.tv.ConfirmHint(), "Fold ") {
			m.View()
			_, c := m.Update(keyMsg("y"))
			cmds, answered = append(cmds, c), true
		}
		var next []tea.Cmd
		for _, c := range cmds {
			for _, msg := range messages(c) {
				_, nc := m.Update(msg)
				next = append(next, nc)
			}
		}
		if cmds = next; len(cmds) == 0 && answered {
			break
		}
	}
}
