package app

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// barOf is the last line of the screen: the bottom bar.
func barOf(m *Model) string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	return lines[len(lines)-1]
}

func (m *Model) tmuxRefusalFor(program string) string { return m.agents.TmuxRefusalFor(program) }
