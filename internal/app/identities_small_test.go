package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestTheWorkersPageInASmallWindowSaysWhatItLeavesOut(t *testing.T) {
	e := rolesEnv(t)
	e.m.openOverlay(ovIdentities)
	for size, want := range map[[2]int]string{{40, 24}: "Muse Code: its own", {80, 12}: "more, ↵ shows", {40, 12}: "more, ↵ shows", {80, 24}: "Muse Code: its own"} {
		send(e.m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		e.m.keys.ReloadRoles(e.m.settingsHost(), "worker.md")
		view := ansi.Strip(e.m.View())
		if !strings.Contains(view, want) || !strings.Contains(view, "↵ edit") {
			t.Errorf("%v lacks %q:\n%s", size, want, view)
		}
		t.Logf("%v\n%s", size, view)
		press(e.m, "enter")
		t.Logf("form %v\n%s", size, ansi.Strip(e.m.View()))
		press(e.m, "esc")
	}
}
