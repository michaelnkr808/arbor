package app

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/filelock"
	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAQuitWaitsForTheSignInNoticeToBeSavedAndWritesNothingAfter(t *testing.T) {
	sc := mcpScene(t)
	m, home := sc.m, sc.m.ws.Home()
	m.agents.TellMCP()
	if m.notice == "" {
		t.Fatal("no sign-in notice")
	}
	lock, err := filelock.Take(context.Background(), filelock.LockPath(filepath.Join(home, "mcp-signin.json")), time.Second, errors.New("busy"))
	if err != nil {
		t.Fatal(err)
	}
	m.Shutdown()
	press(m, "j")
	press(m, "k")
	time.AfterFunc(150*time.Millisecond, func() { _ = lock.Close() })
	m.Shutdown()
	files := func() map[string]time.Time {
		out := map[string]time.Time{}
		if err := filepath.WalkDir(home, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := e.Info()
			if err == nil {
				out[path] = info.ModTime()
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	was := files()
	if !mcpview.LoadSignIn(home).WasTold(workspace.MCPClaude, "gh") {
		t.Error("the quit was done before the notice was saved as told")
	}
	time.Sleep(500 * time.Millisecond)
	now := files()
	for path, at := range now {
		if before, had := was[path]; !had || !before.Equal(at) {
			t.Errorf("%s was written after the quit", path)
		}
	}
	for path := range was {
		if _, has := now[path]; !has {
			t.Errorf("%s was taken away after the quit", path)
		}
	}
}

func TestAQuitKeyOnTheSignInNoticeSavesItAsToldAndASignalDoesNot(t *testing.T) {
	for _, c := range []struct {
		name string
		stop func(*Model)
		told bool
	}{
		{"q", func(m *Model) { press(m, "q") }, true},
		{"ctrl+c", func(m *Model) { send(m, tea.KeyMsg{Type: tea.KeyCtrlC}) }, true},
		{"signal", func(m *Model) { m.Shutdown() }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			sc := mcpScene(t)
			m, home := sc.m, sc.m.ws.Home()
			m.agents.TellMCP()
			if _, open := m.agents.MCPSignInPending(); !open || m.notice == "" {
				t.Fatal("no sign-in notice")
			}
			c.stop(m)
			m.Shutdown()
			if got := mcpview.LoadSignIn(home).WasTold(workspace.MCPClaude, "gh"); got != c.told {
				t.Errorf("after %s the notice is saved as told: %v, want %v", c.name, got, c.told)
			}
		})
	}
}
