package agentsview

import (
	"maps"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is "file under another project": the m key.
//
// The idea in plain words: Arbor sorts every agent under the project whose
// folder it works in. That is right for most agents, but you may run an agent
// for one project from another folder (a scratch folder, a sibling repo). m on
// such an agent opens a small list of your projects; the one you pick becomes
// the agent's home in the list from then on, and its own folder is shown dim
// under it so it is clear it works elsewhere. "Back to automatic" in the same
// list undoes it.
//
// Any agent can be moved, also one Arbor started. An agent Arbor started is
// listed under the project it was started for (startedGroup), whatever folder
// its process moves to later; m overrides that too. Nothing here touches git,
// worktrees or tmux: only where the row is listed changes.
//
// The choice is saved by tmux session name (workspace.AgentFiling), the same
// way notes are, and applied right after every poll to the project grouping
// the poll worked out from folders (a.autoGroups, a.autoCodex).

// filingPicker is the small list of projects while m has it open.
type filingPicker struct {
	Choices []ui.PickerChoice
	Targets []string // the project id of each choice; "" is "Back to automatic"
	Cursor  int
	Key     string // the row key of the agent
	Tmux    string // its tmux session, which is what the choice is saved under
	Name    string
	Where   string // the line under the title
	Project string // the project it is under now
}

// ---- the picker ----

// FilingOpen reports whether the m list has the keyboard.
func (m *State) FilingOpen() bool { return m.agents.FilePicker != nil }

// FilingView is what the m list draws. It uses the picker everything else
// uses, with its own title.
func (m *State) FilingView() ui.AgentPicker {
	p := m.agents.FilePicker
	if p == nil {
		return ui.AgentPicker{}
	}
	return ui.AgentPicker{Choices: p.Choices, Cursor: p.Cursor, Title: "File under a project", Subtitle: p.Where}
}

// BeginFiling is m: open the list of projects for the agent under the cursor,
// or say why there is nothing to do.
func (m *State) BeginFiling() tea.Cmd {
	row, ok := m.CursorRow()
	if why := m.filingRefusal(row, ok); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	p := m.filingChoices(row)
	if len(p.Choices) == 0 {
		m.host.SetNotice("There is no project to file it under yet. Add one with :project")
		return nil
	}
	m.agents.FilePicker = p
	return nil
}

// filingRefusal is why m can't file the row under a project, or "".
func (m *State) filingRefusal(row Row, ok bool) string {
	switch {
	case !ok || row.Head || row.Header:
		return "Select an agent first, then press m to file it under another project"
	case row.ProjectID == RecentKey:
		return "That agent has finished"
	case row.NodeID != "" && !rowKind(row).Known():
		return rowKind(row).Rule(programs.Pause).Reason
	case row.Worker || row.WorkersGroup || row.FinishedGroup || row.TmuxName == "" && row.Session == nil:
		return "m files an agent that runs in tmux; this row is not one"
	case row.TmuxName == "":
		return "m files an agent that runs in tmux; this one does not"
	}
	return ""
}

// filingChoices lists the projects an agent can be filed under, in the
// list's order (by name). Personal has no folder, so no agent
// works in it. A line "Back to automatic" comes last while the agent is filed.
func (m *State) filingChoices(row Row) *filingPicker {
	a := &m.agents
	p := &filingPicker{Key: row.Key, Tmux: row.TmuxName, Name: common.CleanLine(row.Name, 40), Project: row.ProjectID}
	var projects []workspace.Project
	for _, pr := range a.Projects {
		if pr.Path != "" && !pr.IsPersonal() {
			projects = append(projects, pr)
		}
	}
	// By name, each project inside another one indented under it
	// (agents_groups.go).
	ids := make([]string, len(projects))
	for i, pr := range projects {
		ids[i] = pr.ID
	}
	for _, pl := range m.projectTree(ids, func(id string) string { return a.Projects[id].Name }) {
		pr, ok := a.Projects[pl.id]
		if !ok || pr.Path == "" || pr.IsPersonal() {
			continue
		}
		detail := common.DisplayPath(pr.Path, m.host.UserHome())
		if pr.ID == row.ProjectID {
			detail += " · it is here now"
			p.Cursor = len(p.Targets)
		}
		p.Choices = append(p.Choices, ui.PickerChoice{Name: strings.Repeat("  ", pl.level) + common.CleanLine(pr.Name, 30), Detail: detail})
		p.Targets = append(p.Targets, pr.ID)
	}
	if f, filed := a.Filings[row.TmuxName]; filed && f.ProjectID == row.ProjectID {
		p.Choices = append(p.Choices, ui.PickerChoice{Name: "Back to automatic", Detail: "file it by the folder it works in"})
		p.Targets = append(p.Targets, "")
	}
	p.Where = p.Name
	if w := m.WorksIn(row); w != "" {
		p.Where += " · " + w
	} else if dir := m.agentDir(row); dir != "" {
		p.Where += " · works in " + common.DisplayPath(dir, m.host.UserHome())
	}
	return p
}

// FilingKey gives a key to the m list while it is open.
func (m *State) FilingKey(msg tea.KeyMsg) tea.Cmd {
	p := m.agents.FilePicker
	if p == nil {
		return nil
	}
	labels := make([]string, len(p.Choices))
	for i, c := range p.Choices {
		labels[i] = c.Name
	}
	if cmd, used := m.host.OverlayMotion(msg, labels, &p.Cursor, func() tea.Cmd { return m.FilingKey(enterPress) }); used {
		return cmd
	}
	switch msg.String() {
	case "esc":
		m.agents.FilePicker = nil
	case "j", "down":
		p.Cursor = min(p.Cursor+1, len(p.Choices)-1)
	case "k", "up":
		p.Cursor = max(p.Cursor-1, 0)
	case "enter":
		m.agents.FilePicker = nil
		m.chooseFiling(p, p.Cursor)
	}
	return nil
}

// chooseFiling carries out the picked line: file the agent under that project,
// or take it back to the automatic place.
func (m *State) chooseFiling(p *filingPicker, i int) {
	a := &m.agents
	ws := m.host.Workspace()
	if i < 0 || i >= len(p.Targets) {
		return
	}
	target := p.Targets[i]
	if target == "" {
		if err := ws.ClearAgentFiling(p.Tmux); err != nil {
			m.host.SetNotice("Could not save agent_projects.json: " + common.CleanLine(err.Error(), 100))
			return
		}
		delete(a.Filings, p.Tmux)
		m.refile()
		m.host.SetNotice(p.Name + " is filed by its own folder again")
		return
	}
	name := common.CleanLine(a.Projects[target].Name, 30)
	if target == p.Project {
		m.host.SetNotice(p.Name + " is already under " + name)
		return
	}
	if err := ws.SetAgentFiling(p.Tmux, target); err != nil {
		m.host.SetNotice("Could not save agent_projects.json: " + common.CleanLine(err.Error(), 100))
		return
	}
	if a.Filings == nil {
		a.Filings = map[string]workspace.AgentFiling{}
	}
	a.Filings[p.Tmux] = workspace.AgentFiling{ProjectID: target, At: time.Now()}
	m.refile()
	m.setFolded(target, false) // the agent has to be visible where it went
	m.PointAgentsAt(p.Key)
	m.host.SetNotice("Filed " + p.Name + " under " + name)
}

// ---- applying the choices to the poll's grouping ----

// refile rebuilds the project of every session and Codex pane from what the
// poll worked out by folder (a.autoGroups, a.autoCodex) and the saved
// filings. It runs after a poll and after m.
func (m *State) refile() {
	a := &m.agents
	groups := a.autoGroups
	if len(a.Filings) > 0 || len(a.Started) > 0 || len(a.Sessions) > 0 {
		groups = maps.Clone(a.autoGroups)
		if groups == nil {
			groups = map[string]SessionGroup{}
		}
		f := m.readWhoFacts()
		for _, s := range a.Sessions {
			tmux := a.TmuxNames[s.ID]
			// The project the tracking tables give it (tracking.ProjectOf): an
			// agent Arbor started stays with the project it was started for,
			// whatever folder its process moved to; one it did not start goes
			// by the owner's m choice, else its folder.
			if g, ok := m.groupOf(m.whoOf(f, s).project); ok {
				groups[s.ID] = g
			}
			if g, ok := m.filedGroup(tmux); ok {
				groups[s.ID] = g // a saved m choice moves where any agent is drawn
			}
		}
	}
	a.Groups = groups
	if a.autoCodex != nil {
		a.CodexPanes = m.filedCodex(a.autoCodex)
	}
	if a.autoOpenCode != nil {
		a.OpenCodePanes = m.filedCodex(a.autoOpenCode)
	}
	if a.autoBasic != nil {
		a.BasicPanes = m.filedCodex(a.autoBasic)
	}
}

// groupOf is the group of a project by id, false when it is no listed
// project with a folder (then the session stays grouped by its folder).
func (m *State) groupOf(id string) (SessionGroup, bool) {
	p, ok := m.agents.Projects[id]
	if id == "" || !ok || p.Path == "" {
		return SessionGroup{}, false
	}
	return SessionGroup{ProjectID: p.ID, ProjectName: p.Name, Path: p.Path, Found: true}, true
}

// filedGroup is the group of the project the tmux session is filed under. It
// is false when there is no filing or its project is gone (the filing is then
// dropped by the next poll).
func (m *State) filedGroup(tmux string) (SessionGroup, bool) {
	f, ok := m.agents.Filings[tmux]
	if !ok || tmux == "" {
		return SessionGroup{}, false
	}
	p, ok := m.agents.Projects[f.ProjectID]
	if !ok || p.Path == "" {
		return SessionGroup{}, false
	}
	return SessionGroup{ProjectID: p.ID, ProjectName: p.Name, Path: p.Path, Found: true}, true
}

// filedCodex is the Codex panes with the filed ones moved to their project. It
// never changes the slice it is given.
func (m *State) filedCodex(raw []CodexPane) []CodexPane {
	if len(m.agents.Filings) == 0 {
		return raw
	}
	out := make([]CodexPane, len(raw))
	copy(out, raw)
	for i, pane := range out {
		if g, ok := m.filedGroup(pane.Name); ok {
			out[i].ProjectID, out[i].ProjectName, out[i].Found = g.ProjectID, g.ProjectName, true
		}
	}
	return out
}

// loadFilings reads the saved filings after a poll, first dropping the ones
// whose agent is gone (its tmux session no longer exists) or whose project was
// removed. A filing made after the poll began is kept: that poll's answer
// cannot speak for it.
func (m *State) loadFilings(msg ClaudePollMsg) {
	ws := m.host.Workspace()
	a := &m.agents
	var err error
	if !m.readOnly { // a headless report reads the choices but never prunes them
		err = ws.ForgetAgentFilings(func(tmux string, f workspace.AgentFiling) bool {
			if _, ok := a.Projects[f.ProjectID]; !ok && a.Projects != nil {
				return true
			}
			return msg.Tmux.Live != nil && !msg.Tmux.Live[tmux] && !f.At.After(msg.At)
		})
	}
	if err != nil {
		m.host.SetNotice("Could not update agent_projects.json: " + common.CleanLine(err.Error(), 100))
		return
	}
	all, err := ws.AgentFilings()
	if err != nil {
		m.host.SetNotice("Could not read agent_projects.json: " + common.CleanLine(err.Error(), 100))
		return
	}
	a.Filings = all
}

// ---- what a filed row says ----

// agentDir is the folder an agent works in, "" when it is not known.
func (m *State) agentDir(r Row) string {
	switch {
	case r.Outside != nil && r.Outside.Cwd != "":
		return r.Outside.Cwd
	case r.Session != nil:
		return r.Session.Cwd
	}
	return r.PaneDir
}

// WorksIn is the dim words "works in ~/dev/scratch" for a row that is filed
// under a project its folder is not in, "" for any other row. The one screen
// puts it at the front of the selected row's summary line.
func (m *State) WorksIn(r Row) string {
	f, ok := m.agents.Filings[r.TmuxName]
	if !ok || r.TmuxName == "" || r.ProjectID != f.ProjectID {
		return ""
	}
	dir := m.agentDir(r)
	if dir == "" {
		return ""
	}
	if folder := m.projectFolder(f.ProjectID); folder != "" && within(dir, folder) {
		return "" // it works inside the project anyway: nothing to point out
	}
	return "works in " + common.DisplayPath(dir, m.host.UserHome())
}

// within reports whether dir is folder or inside it.
func within(dir, folder string) bool {
	dir, folder = filepath.Clean(dir), filepath.Clean(folder)
	return dir == folder || strings.HasPrefix(dir, folder+string(filepath.Separator))
}
