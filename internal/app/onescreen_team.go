package app

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The :team panel (agentsview/agents_team.go has the idea): a project's team
// file over the right side, "e" to change an agent's line in the owner's
// editor, and ":team refresh" to ask the model again. It is built like
// :brief: the project is the one the cursor is in, and it is refused on
// another machine's rows (remote_guard.go).

// teamOf is the panel's content for a project, nil for a row that is not a
// real project. It reads the file when it draws, as the brief does.
func (m *Model) teamOf(projectID string) *ui.OneTeam {
	info, ok := m.agents.TeamOf(projectID)
	if !ok {
		return nil
	}
	return &ui.OneTeam{Project: info.Project, Text: workspace.TeamPanelBody(info.Text), Age: info.Age, Exists: info.Exists, Off: info.Off, Owned: info.Owned}
}

// teamCommand is the :team word: no argument opens the panel; "refresh"
// asks the model again about the agents of the project the cursor is in
// whose line the owner did not write, and "refresh NAME" about that agent
// (its owner's line handed back to the model).
func (m *Model) teamCommand(arg string) tea.Cmd {
	word, name, _ := strings.Cut(strings.TrimSpace(arg), " ")
	switch word {
	case "":
		return m.openOverlay(ovTeam)
	case "refresh":
		if hider, back := m.listRowHider(); hider != "" {
			m.notice = hiddenRow(":team refresh", "project", hider, back)
			return nil
		}
		id, why := m.briefProjectID("team file")
		if id == "" {
			m.notice = why
			return nil
		}
		cmd, notice := m.agents.TeamRefresh(id, strings.TrimSpace(name))
		m.notice = notice
		return cmd
	}
	m.notice = ":team takes nothing, or refresh [NAME]"
	return nil
}

// teamEditedMsg arrives when the editor opened on a team file's copy has
// closed.
type teamEditedMsg struct {
	Project string
	Err     error
}

// editTeam (e in the :team panel) opens a copy of the project's team file in
// the owner's editor (the hand-off the brief uses); the lines changed in it
// are read back when the editor closes.
func (m *Model) editTeam(projectID string) tea.Cmd {
	if projectID == "" {
		m.notice = "This project has no team file"
		return nil
	}
	path, why := m.agents.TeamEditFile(projectID)
	if why != "" {
		m.notice = why
		return nil
	}
	return agentsHost{m}.EditFile(path, func(err error) tea.Msg { return teamEditedMsg{Project: projectID, Err: err} })
}

// handleTeamEdited reads the owner's lines back, or drops the copy when the
// editor failed.
func (m *Model) handleTeamEdited(msg teamEditedMsg) {
	if msg.Err != nil {
		_ = m.ws.RemoveTeamEdit(msg.Project)
		m.notice = "The editor stopped with an error: " + common.CleanLine(msg.Err.Error(), 80) + ". The team file is unchanged"
		return
	}
	m.notice = m.agents.TeamEdited(msg.Project)
}
