package app

import (
	"os"
	"path/filepath"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/review"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func (m *Model) quietUpdate(msg tea.Msg) (tea.Cmd, bool) {
	if !m.quietMsg(msg) || m.agents.RemoteChanged() {
		return nil, false
	}
	switch msg.(type) {
	case waitTickMsg:
		return m.waitStart(), true
	case themeTickMsg:
		return m.themeLook(), true
	case logoLookMsg:
		return m.logoQuietNext(msg.(logoLookMsg)), true
	case spinner.TickMsg:
		m.spinTicking = false
		return nil, true
	}
	cmd, _ := m.agents.Update(msg)
	return cmd, true
}

func (m *Model) quietMsg(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case waitTickMsg:
		return msg.idle
	case themeTickMsg:
		return msg.same && m.theme.polling && m.wantsKittyTheme()
	case logoLookMsg:
		return m.logoQuiet(msg)
	case spinner.TickMsg:
		return !m.spinning()
	case agentsview.PollWaitMsg:
		return true
	}
	return m.agents.ViewerIdle(msg)
}

func (m *Model) spinning() bool {
	return m.review != nil && m.review.Phase == review.Running
}

func (m *Model) spinnerSync() tea.Cmd {
	if m.spinTicking || !m.spinning() {
		return nil
	}
	m.spinTicking = true
	return m.spinner.Tick
}

func (m *Model) spinnerTick(msg spinner.TickMsg) tea.Cmd {
	if !m.spinning() {
		m.spinTicking = false
		return nil
	}
	var cmd tea.Cmd
	m.spinner, cmd = m.spinner.Update(msg)
	return cmd
}

func waitRequestFor(home, pane string) bool {
	if _, err := os.Stat(filepath.Join(home, workspace.NextRequestFile)); err == nil {
		return true
	}
	if path := putBackRequestPath(home, pane); path != "" {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

func themeUnchanged(path string, t themeState) bool {
	info, err := os.Stat(path)
	if err != nil {
		return t.failed
	}
	return !t.failed && info.ModTime().Equal(t.mtime) && info.Size() == t.size
}
