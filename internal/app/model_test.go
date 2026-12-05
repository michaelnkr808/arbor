package app

import (
	"os"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
)

// newTestModel builds a model with a project open (and no agents) and sends it
// a window size, the way Bubbletea does right after startup.
func newTestModel(t *testing.T) *Model {
	t.Helper()
	m := newProjectEnv(t).m
	send(m, tea.WindowSizeMsg{Width: 120, Height: 30})
	return m
}

// send feeds one message into the model, like Bubbletea's event loop does.
func send(m *Model, msg tea.Msg) {
	m.Update(msg)
}

// press sends a key by its name, such as "j", "enter" or "tab".
func press(m *Model, name string) {
	keys := map[string]tea.KeyType{
		"enter": tea.KeyEnter, "tab": tea.KeyTab, "esc": tea.KeyEsc,
		"up": tea.KeyUp, "down": tea.KeyDown,
	}
	if k, ok := keys[name]; ok {
		send(m, tea.KeyMsg{Type: k})
		return
	}
	send(m, namedKey(name))
}

// isQuit runs a command and reports whether it produced a tea.QuitMsg.
func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestQuitKeys(t *testing.T) {
	m := newTestModel(t)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if !isQuit(cmd) {
		t.Error("q in the tree pane should quit")
	}
	press(m, "tab")
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if !isQuit(cmd) {
		t.Error("ctrl+c in the right pane should quit")
	}
}

func TestSaveOnQuit(t *testing.T) {
	e := newProjectEnv(t)
	path := e.ws.SessionPath(e.a.ID)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	m := e.m
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if m.SaveErr() != nil {
		t.Fatalf("save failed: %v", m.SaveErr())
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("session file was not written: %v", err)
	}
}

// goView switches to a view the way the digit keys used to (they are gone: a
// view is reached from the one screen, or from a panel opened with ":"). It
// returns what the key press would have started (AfterKey), so a test can feed it.
func goView(m *Model, v common.ViewKind) tea.Cmd {
	m.showView(v)
	if m.width > 0 {
		m.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height}) // oneSync, as after any key
	}
	m.View() // a panel takes keys once it has been drawn
	return m.agentsAfterKey()
}

// pressC presses c on the one screen, where it opens the picker. A test model
// that has no key setup starts in the zero view, so it goes there first.
func pressC(m *Model) {
	if m.view != common.ViewAgents {
		goView(m, common.ViewAgents)
	}
	press(m, "c")
}
