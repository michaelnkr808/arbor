package agentsview

import (
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/flagwords"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// decorateRow adds the Claude Code session title to a row. It does nothing for
// a row that is not an agent in a tmux session.
func (m *State) decorateRow(row *Row) {
	if row.TmuxName == "" || row.Session == nil {
		return
	}
	row.Title = sessionTitle(*row.Session, row.TmuxName)
}

// sessionTitle is the Claude Code title of a session that lives in the tmux
// session tmux: its own name for the conversation, when it has one and it
// says something different from the tmux name.
func sessionTitle(s claudecode.Session, tmux string) string {
	title := common.CleanLine(s.Name, common.MaxTitleRunes)
	if title == "" || title == common.CleanLine(tmux, common.MaxTitleRunes) {
		return ""
	}
	return title
}

// addTitle fills the detail's title for an agent in a tmux session.
func (m *State) addTitle(d *ui.ClaudeDetail, tmux, title string) {
	if tmux == "" {
		return
	}
	d.Title = title
}

// ExtraFlagsOf is extraFlagsOf for the row of an agent, for the list's right pane.
func (m *State) ExtraFlagsOf(row Row) string {
	return flagwords.Shown(m.extraFlagsOf(row.ProjectID, row.TmuxName))
}

// extraFlagsOf are the owner's extra flags of the agent in a tmux session of a
// project: from this run's start record, else from the agent's saved record.
// Tmux session names are one namespace for every project, so a record of
// another project's agent that has the same name is never read.
func (m *State) extraFlagsOf(project, tmux string) string {
	if tmux == "" {
		return ""
	}
	if st, ok := m.agents.Started[tmux]; ok && st.Flags != "" && (st.ProjectID == "" || project == "" || st.ProjectID == project) {
		return st.Flags
	}
	if r, ok := m.roles.get(tmux); ok && (r.Project == "" || project == "" || r.Project == project) {
		return r.Flags
	}
	return ""
}
