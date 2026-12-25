package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

func handStartedEnv(t *testing.T, p startedProgram, start string) *deskEnv {
	t.Helper()
	e := newDeskEnv(t)
	e.setSessions("pg")
	e.setPanes("pg\t%5\t" + p.paneCommand + "\t" + e.a.Path + "\t1700000000\t" + start)
	e.listing()
	e.poll(t)
	goView(e.m, common.ViewAgents)
	e.m.agents.PointAgentsAt(p.runtime + ":pg")
	e.m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	_ = oneScreenText(e.m)
	return e
}

func TestAnAgentStartedByHandIsNotSaidToBeAnOlderArbors(t *testing.T) {
	for _, p := range startedPrograms {
		want := "Arbor didn't start this " + p.name + " agent, so it doesn't know which " + p.name + " session it is in"
		for _, start := range []string{"", "-zsh", p.paneCommand, "\"/opt/my tools/" + p.paneCommand + "\" --continue"} {
			acts := map[string]func(m *Model){
				"w":           func(m *Model) { press(m, "w") },
				":restart":    func(m *Model) { command(m, "restart") },
				":restart pg": func(m *Model) { command(m, "restart pg") },
				":close":      func(m *Model) { command(m, "close") },
			}
			if p.runtime == "opencode" {
				acts["b"] = func(m *Model) { press(m, "b") }
			}
			for name, act := range acts {
				e := handStartedEnv(t, p, start)
				act(e.m)
				if !strings.Contains(e.m.notice, want) || strings.Contains(e.m.notice, "older Arbor") {
					t.Errorf("%s started with %q, %s: %q, want %q", p.name, start, name, e.m.notice, want)
				}
			}
		}
	}
}
