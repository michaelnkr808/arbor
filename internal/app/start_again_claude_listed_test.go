package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
)

func TestAnAgentAlreadyListedAsTheStartAnswersIsSaidOnce(t *testing.T) {
	realProcesses(t)
	commands := map[string]string{"w": "list", "restart": "report"}
	wAndRestart(t, func(t *testing.T, r *cutRig, _ tea.Msg, start func() tea.Cmd) {
		command := commands["w"]
		if strings.Contains(t.Name(), "/restart/") {
			command = commands["restart"]
		}
		r.answersDuring(start(), func(answer func()) {
			r.listClaude()
			reads := 0
			h := r.commandReadsAfter(command, func() {
				if reads++; reads == 2 {
					answer()
				}
			})
			for range 2 {
				h.Poll()
			}
			if said := saysOfAgents(h); len(said) != 1 || r.k.IsClaudeCode() && strings.Contains(said[0], agentsview.ListStarting) {
				t.Errorf("%s says %q, want the running keen once", command, said)
			}
		})
	})
}
