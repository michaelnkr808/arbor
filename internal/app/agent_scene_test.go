package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// sceneSidebar is the pane swap for the tests that show agents: it records which pane
// was asked to be shown.
type sceneSidebar struct {
	*fakeShown
	toggled []string
}

func (w *sceneSidebar) Toggle(_ context.Context, t tmuxdesk.Target, _ string) (tmuxdesk.Outcome, error) {
	w.toggled = append(w.toggled, t.PaneID)
	w.origins = map[string]string{t.PaneID: t.Session}
	return tmuxdesk.Shown, nil
}

// agentScene is n agents in tmux in project A, each with a screen the fake
// tmux prints for its pane: agent-00 works, agent-01 is idle, agent-02 needs
// you, and so on round. One finished agent is listed too.
type agentScene struct {
	*deskEnv
	side *sceneSidebar
}

func scenePane(i int) int { return 2000 + i*10 }

// sceneSession is agent i of the scene, as claude lists it.
func sceneSession(e *deskEnv, i int) fakeSession {
	pane := scenePane(i)
	s := fakeSession{ID: fmt.Sprintf("scene%04d", i), Name: fmt.Sprintf("agent-%02d", i), Cwd: e.a.Path, PID: pane + 5, Age: time.Minute}
	switch i % 3 {
	case 0:
		s.State, s.Status = "working", "busy"
	case 1:
		s.State, s.Status = "working", "idle"
	case 2:
		s.State, s.Status, s.Waiting = "blocked", "waiting", "permission prompt"
	}
	return s
}

func newAgentScene(t *testing.T, n, w, h int) *agentScene {
	t.Helper()
	e := newDeskEnv(t)
	caps := t.TempDir()
	t.Setenv("FAKE_TMUX_CAPDIR", caps)
	var sessions []fakeSession
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("agent-%02d", i)
		pane := scenePane(i)
		e.hostInTmux(name, pane, pane+5)
		sessions = append(sessions, sceneSession(e, i))
		screen := fmt.Sprintf("$ make test\nok   pkg/%s  0.%ds\n● Ran the tests for %s\n  Next: write the docs\n\n> \n\n", name, i, name)
		if err := os.WriteFile(filepath.Join(caps, "_"+strconv.Itoa(pane)), []byte(screen), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.hostInTmux("gone-one", 9000, 9005)
	sessions = append(sessions, fakeSession{ID: "scenegone", Name: "gone-one", Cwd: e.a.Path, PID: 9005, State: "done", Status: "idle", Age: time.Hour})
	e.listing(sessions...)
	e.poll(t)
	autoClock(e.m)
	e.m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	e.m.showViewRaw(common.ViewAgents)
	return &agentScene{deskEnv: e, side: &sceneSidebar{fakeShown: &fakeShown{}}}
}

// drawnKeys presses keys with the screen drawn before each.
func drawnKeys(m *Model, keys ...string) {
	for _, k := range keys {
		m.View()
		press(m, k)
	}
	m.View()
}
