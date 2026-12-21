package app

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
)

// This file is the project-wide form of :restart: the same command, typed
// with the list's cursor on a project's heading, acts on that whole project.
//
// The idea in plain words: no new command to learn for a mass action. The
// heading stands for its project, so :restart there restarts that project's
// agents (the plan, skips and question of :restart, scoped to the project).
// With the cursor anywhere else, and :restart NAME, nothing changes. A
// machine's heading and Recent have no agents of this computer to act on,
// so they refuse with the reason. The same holds for w on a heading, which
// pauses the whole project (pause_project.go, pauseHeadingRefusal).

// headingUnderCursor is the heading the list's cursor rests on, when the list
// is in sight (nothing hides its cursor row). ok is false anywhere else.
func (m *Model) headingUnderCursor() (agentsview.Row, bool) {
	if hider, _ := m.listRowHider(); hider != "" {
		return agentsview.Row{}, false
	}
	row, ok := m.agents.CursorRow()
	if !ok || !row.Head {
		return agentsview.Row{}, false
	}
	return row, true
}

// headingRefusal is why a project-wide word can't run on this heading, ""
// when it can: another computer's heading and Recent hold no agent of this
// computer to act on, and Other's agents are in no project (one line at 80
// columns).
func headingRefusal(word string, row agentsview.Row) string {
	switch {
	case row.Remote != nil:
		machine := "another computer"
		if row.Remote.Machine != "" {
			machine = common.CleanLine(row.Remote.Machine, 30)
		}
		return ":" + word + " on a heading acts on a project of this computer; " + machine + "'s agents are its own: run :" + word + " in Arbor on " + machine
	case row.ProjectID == agentsview.RecentKey:
		return "Recent lists past conversations, none of them running, so :" + word + " has nothing to act on there; put the cursor on a project's heading"
	case row.ProjectID == "" && word == "restart":
		return "Other's agents are in no project: :restart NAME, or :restart off a heading"
	case row.ProjectID == "":
		return "Other's agents are in no project: :" + word + " each one from its own row"
	}
	return ""
}

// restartCommand is :restart: NAME restarts that agent, the cursor on a
// project's heading restarts that project's agents, anywhere else every idle
// agent.
func (m *Model) restartCommand(arg string) tea.Cmd {
	if arg != "" {
		key, why := m.agentNamed(arg, "restart")
		if why != "" {
			m.notice = why
			return nil
		}
		return m.tv.BeginRestartOne(key)
	}
	row, ok := m.headingUnderCursor()
	if !ok {
		if line, on := m.agents.CursorRow(); on && line.ProjectID == agentsview.RecentKey && m.rowShown() {
			// A line of Recent: that agent ended. :restart off a heading
			// means every idle agent, which this line does not stand for.
			m.notice = headingRefusal("restart", line)
			return nil
		}
		return m.tv.BeginRestartAll()
	}
	if why := headingRefusal("restart", row); why != "" {
		m.notice = why
		return nil
	}
	if why := m.agents.CursorJumped(":restart"); why != "" { // the heading took the cursor a moment ago
		m.notice = why
		return nil
	}
	return m.tv.BeginRestartProject(row.ProjectID, row.Name)
}
