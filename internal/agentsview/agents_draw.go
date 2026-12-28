package agentsview

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// This file draws the Agents view: the list on the left and the details of the
// selected session on the right. What the rows and details contain is decided
// in agents.go.

// ---- drawing ----

// StatusNote is what the one screen's bottom line says, in amber, about the
// Claude Code list: that claude is not installed, or that the last poll failed
// and the list shown is the previous one; else how many agents a restart
// stopped (agents_restore.go). "" when there is nothing to say.
func (m *State) StatusNote() string {
	switch {
	case m.agents.Answer.Wait.waiting:
		return replyWaitingNote
	case m.claudeEnabled() && !m.agents.Found && m.agents.OthersFound:
		return "Claude Code wasn't found on PATH; c starts the other programs you have"
	case !m.claudeEnabled() || !m.agents.Found:
		return "c is off: an agent program wasn't found on PATH"
	case m.agents.PollErr != "":
		return "Couldn't refresh the Claude list (" + m.agents.PollErr + "); showing the last one"
	}
	return m.RestoreNote() // agents stopped by a restart (agents_restore.go)
}

// agentsDetail draws the right pane of the Agents view.
func (m *State) agentsDetail(width, height int) string {
	if pane, ok := m.diffPane(width, height); ok { // D (agents_diff.go)
		return pane
	}
	row, ok := m.CursorRow()
	switch {
	case !ok:
		if m.OnlyOtherPrograms() {
			return ui.RenderEmptyDetail("Select an agent to see it here. Press c to start an agent.", width, height)
		}
		return ui.RenderEmptyDetail("Select an agent to see it here. Press c to start an agent.", width, height)
	case row.Head:
		return m.headingDetail(row, width, height)
	case row.ProjectID == RecentKey:
		return m.recentDetail(row, width, height)
	case row.Worker:
		return ui.RenderClaudeDetail(m.workerDetail(row), width, height) // agents_crew.go
	case row.Worktree != "":
		return ui.RenderClaudeDetail(m.worktreeDetail(row), width, height)
	case row.Session == nil && row.TmuxName != "":
		return ui.RenderClaudeDetail(m.slim(m.withAnswer(m.UnlistedDetail(row), row), row), width, height)
	case row.Session != nil:
		sel, _ := m.CurrentSelection()
		d := m.DetailFor(sel)
		m.addTitle(&d, row.TmuxName, row.Title) // only here: Home's detail leaves Claude's title out
		d.ExtraFlags = m.ExtraFlagsOf(row)
		m.addCrewNotes(&d, row.Session.ID) // a blocked worker, or the "can't read" note (agents_crew.go)
		d = m.withAnswer(d, row)
		d = m.slim(d, row) // tmux, background and terminal Claude rows all get the slim preview
		return ui.RenderClaudeDetail(d, width, height)
	}
	var node *tree.Node
	if t := m.treeOf(row.ProjectID); t != nil {
		node = t.Get(row.NodeID)
	}
	if node == nil {
		return ui.RenderEmptyDetail("That node no longer exists.", width, height)
	}
	d := ui.ClaudeDetail{
		Name: "[" + node.ID + "] " + node.Title, Project: m.projectNameOf(row.ProjectID),
		State: common.NodeStateWords(node),
		Hint:  "Press enter to open its node; answer it there.",
	}
	if line := m.HeldLine(row); line != "" {
		d.Answer = []string{line}
	}
	return ui.RenderClaudeDetail(d, width, height)
}

// nodeProjectName is the name of the project whose records hold the node, the
// open project's when none does.
func (m *State) nodeProjectName(n *tree.Node) string {
	for _, p := range m.host.ProjectTrees() {
		if n != nil && p.Tree.Get(n.ID) == n {
			return m.projectNameOf(p.ID)
		}
	}
	return m.host.ProjectName()
}

// DetailFor builds the right pane's data for a Claude session, from the
// poll, the Arbor node (if Arbor started it) and the last output read.
func (m *State) DetailFor(sel Selection) ui.ClaudeDetail {
	a := &m.agents
	d := ui.ClaudeDetail{}
	if node := sel.Node; node != nil {
		d.Name, d.State = node.ClaudeName, common.ClaudeNodeWords(node)
	}
	s := sel.Session
	if s == nil {
		// Claude no longer lists it (or has not yet): show what the node knows,
		// in the project whose records hold it.
		d.Project = m.nodeProjectName(sel.Node)
		d.Hint = "Claude Code doesn't list this session."
		return d
	}
	d.Name = m.agentName(*s)
	d.State = common.ClaudeStateWords(string(s.State))
	d.Project = "Other"
	if g := a.Groups[s.ID]; g.Found {
		d.Project = g.ProjectName
	}
	if !s.Started.IsZero() {
		d.Started = common.HumanAgo(time.Since(s.Started))
	}
	if tmux := m.tmuxNameOf(s.ID); tmux != "" {
		return m.tmuxDetail(d, *s, tmux)
	}
	d.State = "terminal session"
	d.Hint = "This is one of your own terminals, so Arbor lists it but leaves it alone."
	return d
}

// tmuxDetail finishes the right pane for an agent that lives in a tmux
// session: no screen is drawn (Enter shows the
// real terminal), and how to open it and get back.
func (m *State) tmuxDetail(d ui.ClaudeDetail, s claudecode.Session, tmux string) ui.ClaudeDetail {
	if m.runsSkipping(programs.ByID(programs.IDClaudeCode), tmux, m.agents.TmuxPanes[s.ID], m.agents.PanePIDs[s.ID]) {
		d.State += ", permission prompts skipped"
	}
	d.Hint = m.tmuxHint()
	return d
}
