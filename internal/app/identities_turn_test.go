package app

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestTheTurnQuestionShowsItsAnswerKeysInSmallWindows(t *testing.T) {
	e := rolesEnv(t)
	path := e.ws.RolePath("worker.md")
	if err := os.WriteFile(path, []byte("---\nname: Worker\nkind: headless\nbackend: codex\npermission: plan\n---\nMine.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.m.openOverlay(ovIdentities)
	for _, size := range [][2]int{{120, 40}, {80, 24}, {80, 15}, {40, 24}, {40, 15}, {40, 12}, {40, 10}} {
		send(e.m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		e.m.keys.ReloadRoles(e.m.settingsHost(), "worker.md")
		press(e.m, "t")
		view := ansi.Strip(e.m.View())
		if !strings.Contains(view, "y/n") || !strings.Contains(view, "kind: headless") {
			t.Errorf("%v:\n%s", size, view)
		}
		if size[1] == 12 || size[1] == 24 {
			t.Logf("%v:\n%s", size, view)
		}
		press(e.m, "n")
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "kind: headless") {
		t.Errorf("changed without a yes:\n%s", data)
	}
}
