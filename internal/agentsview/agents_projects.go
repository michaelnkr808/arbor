package agentsview

import (
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is about projects as the unit of the Agents view.
//
// The idea in plain words: a project (a folder, usually a repo) is how agents
// are organised. Every Claude or Codex agent Arbor can see is filed under the
// project whose folder it works in, and the project's heading is a real row:
// you can fold it, start an agent into it, or press enter on it to jump to the
// agent in it that wants you most. An agent whose folder is not a project yet
// sits under "Other", and a adds that folder as a project.
//
// Nothing here talks to Claude or tmux. Fold state is memory only (it lives in
// agentsState and is forgotten when Arbor quits).

// ---- reading the project list in the poll ----

// listedProjectIDs is every listed project's id, as the last poll read the
// list; before the first poll, every project whose records Arbor holds.
func (m *State) listedProjectIDs() []string {
	var ids []string
	if m.agents.Projects != nil {
		for id := range m.agents.Projects {
			ids = append(ids, id)
		}
		return ids
	}
	for _, p := range m.host.ProjectTrees() {
		ids = append(ids, p.ID)
	}
	return ids
}

// NoteProject adds a project the user just added to the list Arbor shows, so
// its heading is there at once, before the next poll reads the list again
// (that poll still brings in its agents and its parent).
func (m *State) NoteProject(p workspace.Project) {
	if m.agents.Projects == nil { // no poll has read the list yet: read it now
		m.agents.Projects = projectsByID(m.host.Workspace())
		if m.agents.Projects == nil {
			return // unreadable: the next poll lists it
		}
	}
	m.agents.Projects[p.ID] = p
}

// ForgetProject takes a removed project off the list Arbor shows at once,
// before the next poll reads the list again.
func (m *State) ForgetProject(id string) {
	delete(m.agents.Projects, id)
}

// GoToProject puts the cursor on a project's heading, opening the project
// (and every project it sits in) when it is folded. It is false when the list
// does not show that project.
func (m *State) GoToProject(id string) bool {
	for _, p := range append([]string{id}, m.ancestorsOf(id)...) {
		if m.isFolded(p) {
			m.setFolded(p, false)
		}
	}
	for i, r := range m.AgentRows() {
		if r.Head && r.ProjectID == id && r.Remote == nil {
			m.agents.Cursor, m.agents.CursorKey = i, r.Key
			return true
		}
	}
	return false
}

// StartIn is c on a project of the Projects page: the picker opens to start
// an agent in that project's folder.
func (m *State) StartIn(p workspace.Project) tea.Cmd {
	if p.IsPersonal() || p.Path == "" {
		m.host.SetNotice(personalNoFolder)
		return nil
	}
	return m.openPickerFor(startTarget{Id: p.ID, Name: p.Name, Dir: p.Path})
}

// NoProjectUnderCursor is the refusal of an action about a project when the
// list's cursor is in none.
const NoProjectUnderCursor = "Put the cursor on a project first (its heading or one of its agents); :project lists them"

// personalNoFolder is the refusal of c in Personal, which has no folder.
const personalNoFolder = "Personal has no folder, so an agent can't start there: pick a project with a folder"

// projectsByID is every project by id. It runs in the poll command (a
// goroutine) because it reads the project list from disk; nil means the list
// could not be read.
func projectsByID(ws *workspace.Workspace) map[string]workspace.Project {
	all, err := ws.ListProjects()
	if err != nil {
		return nil
	}
	byID := map[string]workspace.Project{}
	for _, p := range all {
		byID[p.ID] = p
	}
	return byID
}

// projectFolder is the folder of a project by id, or "" when it is unknown
// (or the project has no folder, like Personal).
func (m *State) projectFolder(id string) string {
	if id == m.host.Project().ID {
		return m.host.Project().Path
	}
	if dir := m.agents.Projects[id].Path; dir != "" {
		return dir
	}
	for _, g := range m.agents.Groups {
		if g.Found && g.ProjectID == id {
			return g.Path
		}
	}
	return ""
}

// ---- headings ----

// Heading markers: the tree's own symbols for open and folded.
const (
	MarkOpen   = "▼"
	MarkFolded = "▸"
)

// projectBlock is one project's part of the list: its heading, then (unless
// folded) its agents and worker worktrees. id is the project id, "" for
// Other. always shows the heading even with no agents under it: every listed
// project shows (agentRowsWith), Other only when it has agents. A project
// with nothing in it is just its heading. A project with others inside it
// (hasChildren) shows too, the children's blocks after its heading. inside is what the heading
// counts: the project's own agents and those of every project inside it. waits
// says that one of them needs you, also one behind a closed workers line.
// Every row of the block remembers its project, so c, a and the fold keys
// know where the cursor is. honorFolds false lays the block out open even
// when it is folded (enter on a folded heading needs to see inside).
func (m *State) projectBlock(id, title string, items, inside []Row, waits, hasChildren, always, honorFolds bool) []Row {
	if len(items) == 0 && !always && !hasChildren {
		return nil
	}
	folded := honorFolds && m.isFolded(id)
	mark := MarkOpen
	if folded {
		mark = MarkFolded
	}
	head := Row{Head: true, ProjectID: id, Key: "head:" + id}
	head.AgentRow = ui.AgentRow{Header: true, Name: title, Fold: mark}
	if agents := withoutWorkers(inside); len(agents) > 0 { // a lead's workers are not agents of their own here
		rank := worstRank(agents)
		if waits {
			rank = RankNeedsYou
		}
		head.Summary = common.Plural(len(agents), "agent") + " · " + rankWords(rank)
		head.ShortSummary = strconv.Itoa(len(agents)) + " · " + rankWords(rank)
		head.Warn = rank <= RankQuiet
	}
	rows := []Row{head}
	if folded {
		return rows
	}
	rows = append(rows, items...)
	rows = append(rows, m.worktreeRows(id)...)
	for i := 1; i < len(rows); i++ {
		rows[i].ProjectID = id
	}
	return rows
}

// effectiveRank is how urgent a row is, in the desk's ranks. An Arbor node
// that is running has no rank of its own (it counts as working); one that
// waits for an answer carries the warning flag. A faint terminal session
// (Arbor can't open it) counts as idle so it never sets a heading's state.
func effectiveRank(r Row) agentRank {
	switch {
	case r.Dim:
		return RankIdle
	case r.Warn && r.Rank == RankQuiet:
		return RankQuiet
	case r.Warn:
		return RankNeedsYou
	case r.NodeID != "":
		return RankWorking
	}
	return r.Rank
}

// worstRank is the most urgent state among the rows (the lowest rank).
func worstRank(rows []Row) agentRank {
	worst := RankOther
	for _, r := range rows {
		worst = min(worst, effectiveRank(r))
	}
	return worst
}

// rankWords says a rank in the words the rows use.
func rankWords(rank agentRank) string {
	switch rank {
	case RankNeedsYou:
		return "needs you"
	case RankQuiet:
		return "quiet"
	case RankWorking:
		return "working"
	case RankIdle:
		return "idle"
	case RankOther:
		// finished or unknown: the words returned below
	}
	return "finished"
}

// headingDetail is the right pane for a project heading.
func (m *State) headingDetail(head Row, width, height int) string {
	d := ui.InfoDetail{Title: head.Name}
	if head.ProjectID == RecentKey {
		d.Fields = []ui.InfoField{{Label: "Today", Value: common.Plural(len(m.history.Today), "agent") + " finished"}}
		d.Hint = "Enter or za opens this list. Enter on a record shows it here."
		return ui.RenderInfoDetail(d, width, height)
	}
	rows := m.agentRowsWith(false) // the whole block, folded or not
	var agents []Row
	for _, r := range rows {
		if r.ProjectID == head.ProjectID && !r.Header && r.Worktree == "" && !r.Worker && !r.WorkersGroup && !r.FinishedGroup {
			agents = append(agents, r)
		}
	}
	if head.ProjectID == "" {
		d.Fields = []ui.InfoField{{Label: "Agents", Value: common.Plural(len(agents), "agent")}}
		d.Hint = "These agents work in folders that are not projects yet. Select one and press a to add its folder as a project."
		return ui.RenderInfoDetail(d, width, height)
	}
	if dir := m.projectFolder(head.ProjectID); dir != "" {
		d.Fields = append(d.Fields, ui.InfoField{Label: "Folder", Value: common.DisplayPath(dir, m.host.UserHome())})
	}
	state := "nothing running"
	if len(agents) > 0 {
		state = common.Plural(len(agents), "agent") + ", " + rankWords(worstRank(agents)) + " first"
	}
	d.Fields = append(d.Fields, ui.InfoField{Label: "Agents", Value: state})
	if up := m.parentOf(head.ProjectID); up != "" {
		d.Fields = append(d.Fields, ui.InfoField{Label: "Inside", Value: m.projectNameOf(up)})
	}
	if kids := m.childrenOf(head.ProjectID); len(kids) > 0 {
		d.Fields = append(d.Fields, ui.InfoField{Label: "Projects in it", Value: strconv.Itoa(len(kids))})
	}
	d.Hint = "Enter jumps to the agent that needs you most. za folds this project. c starts an agent in it."
	return ui.RenderInfoDetail(d, width, height)
}

// ---- folding ----

// isFolded reports whether a project's block is folded to its heading. Other
// starts folded (a crowd of sessions that are not yours should show as a
// count) and opens when the user opens it; the others start open.
func (m *State) isFolded(id string) bool {
	if id == "" {
		return !m.agents.OtherOpen
	}
	return m.agents.Folded[id]
}

// setFolded folds or opens a project's block.
func (m *State) setFolded(id string, folded bool) {
	if id == "" {
		m.agents.OtherOpen = !folded
		return
	}
	if m.agents.Folded == nil {
		m.agents.Folded = map[string]bool{}
	}
	m.agents.Folded[id] = folded
	if !folded { // a project inside a folded one is only seen when that one opens too
		for _, a := range m.ancestorsOf(id) {
			m.agents.Folded[a] = false
		}
	}
}

// foldKey is the second key of z with vim mode off: o opens, c closes, a
// toggles. Anything else cancels.
func (m *State) foldKey(key string) {
	switch key {
	case "o", "c", "a":
		m.agentsFold(key)
	}
}

// agentsFold folds the project the cursor is in: "o" opens it, "c" closes it,
// "a" toggles. It works from the heading or from any row under it. Closing
// puts the cursor on the heading, since the row it was on is hidden now.
func (m *State) agentsFold(op string) {
	row, ok := m.CursorRow()
	if !ok {
		return
	}
	if m.foldCrew(op, row) { // on a lead or one of its workers, z folds the workers (agents_crew.go)
		return
	}
	id := row.ProjectID
	if id == RecentKey { // Recent starts folded, so its flag is "open" (agents_history.go)
		m.history.Open = op == "o" || (op == "a" && !m.history.Open)
		if !m.history.Open {
			m.PointAgentsAt("head:" + id)
		}
		return
	}
	switch op {
	case "o":
		m.setFolded(id, false)
	case "c":
		m.setFolded(id, true)
	default:
		m.setFolded(id, !m.isFolded(id))
	}
	if m.isFolded(id) {
		m.PointAgentsAt("head:" + id)
	}
}

// PointAgentsAt moves the Agents cursor to the row with this key, if it is
// listed.
func (m *State) PointAgentsAt(key string) { m.pointAt(key) }

func (m *State) pointAt(key string) bool {
	for i, r := range m.AgentRows() {
		if r.Key == key {
			m.agents.Cursor, m.agents.CursorKey = i, key
			return true
		}
	}
	return false
}

// agentsEnterHeading is enter on a project heading: it jumps to the agent in
// the project that needs you first, then one that is working, then idle, with
// the same enter as on that row (so the two-step attach still asks twice). A
// folded project opens so the cursor can be on the agent. The note rows and
// the faint terminal sessions are skipped: Arbor can't open those.
func (m *State) agentsEnterHeading(head Row) tea.Cmd {
	if head.ProjectID == RecentKey { // nobody to jump to: enter opens or closes Recent
		m.agentsFold("a")
		return nil
	}
	rows := m.agentRowsWith(false)
	best := m.headingTarget(rows, head)
	if best < 0 || !m.PointAtAgent(rows[best].Key) {
		notice := "Nothing in " + common.CleanLine(head.Name, 40) + " that Arbor can open"
		if m.headingIsEmpty(rows, head) {
			notice += "; c starts an agent in it"
		}
		m.host.SetNotice(notice)
		return nil
	}
	return m.agentsEnter()
}

func (m *State) headingIsEmpty(rows []Row, head Row) bool {
	for _, r := range rows {
		if m.projectWithin(r.ProjectID, head.ProjectID) && !r.Head && !r.Header {
			return false
		}
	}
	return true
}

func (m *State) headingTarget(rows []Row, head Row) int {
	best := -1
	for i, r := range rows {
		if !m.projectWithin(r.ProjectID, head.ProjectID) || r.Head || r.Header || r.Dim || r.Worker || !r.Selectable() {
			continue
		}
		if best < 0 || effectiveRank(r) < effectiveRank(rows[best]) {
			best = i
		}
	}
	return best
}

// workerMarker is the folder a Claude Code lead puts its workers' worktrees
// in, inside the repo.
const workerMarker = "/.claude/worktrees/"

// agentsAdopt is a in the Agents view: on an agent under "Other", add the
// folder it works in as a project. The agent moves under that project's
// heading on the next poll, so one is started now. The folder is added as it
// is; a worktree inside another repo is not second-guessed.
func (m *State) agentsAdopt() tea.Cmd {
	row, ok := m.CursorRow()
	switch {
	case !ok:
		m.host.SetNotice("Select an agent under Other, then press a to add its folder as a project")
		return nil
	case row.Head || row.ProjectID != "":
		m.host.SetNotice("a adds the folder of an agent under Other as a project")
		return nil
	}
	dir := row.PaneDir
	if row.Session != nil {
		dir = row.Session.Cwd
	}
	if !filepath.IsAbs(dir) {
		m.host.SetNotice("Arbor doesn't know which folder that agent works in")
		return nil
	}
	// A worker's worktree is filed under its repo anyway, so add the repo.
	if i := strings.Index(dir, workerMarker); i > 0 {
		dir = dir[:i]
	}
	if !m.host.AddProject(dir) {
		return nil
	}
	m.host.SetNotice(m.host.Notice() + "; its agents move under it on the next refresh")
	return m.pollNow()
}

// ---- starting into a project ----

// startTarget is the project an agent starts in. The zero value means the
// window's own project (the folder Arbor was started in): c never leaves it
// zero on the list (pickerTarget refuses with no project under the cursor);
// a start from outside the list (Home) still uses it.
type startTarget struct {
	Id, Name, Dir string
}

// orOpen fills in the window's own project when no other was chosen.
func (m *State) orOpen(t startTarget) startTarget {
	if t.Dir != "" {
		return t
	}
	return startTarget{Id: m.host.Project().ID, Name: m.host.Project().Name, Dir: m.host.Project().Path}
}

// pickerTarget is the project c starts in: the one the Agents cursor is in
// (its heading or one of its rows). With no row under the cursor c refuses:
// no project shows as "open", so none is taken by default. The second result
// is why c can't open the picker, or "".
func (m *State) pickerTarget() (startTarget, string) {
	if m.host.View() != common.ViewAgents {
		return startTarget{}, ""
	}
	row, ok := m.CursorRow()
	if !ok {
		return startTarget{}, NoProjectUnderCursor
	}
	if row.ProjectID == RecentKey {
		return startTarget{}, "That is a finished agent"
	}
	if row.ProjectID == "" {
		return startTarget{}, "Those agents aren't in a project yet: press a (or :adopt) on one to add its folder, then c"
	}
	if row.ProjectID == workspace.PersonalID {
		return startTarget{}, personalNoFolder
	}
	dir := m.projectFolder(row.ProjectID)
	if dir == "" {
		return startTarget{}, "Arbor doesn't know that project's folder yet; try again after the next refresh"
	}
	return startTarget{Id: row.ProjectID, Name: m.projectNameOf(row.ProjectID), Dir: dir}, ""
}

// ProjectsListed is every listed project by id, as the last poll read the
// list; ok is false while no list has been read.
func (m *State) ProjectsListed() (map[string]workspace.Project, bool) {
	return m.agents.Projects, m.agents.Projects != nil
}

// projectNameOf is a project's name by id, taken from the groups the poll
// found (the heading shows the same name).
func (m *State) projectNameOf(id string) string {
	if p, ok := m.agents.Projects[id]; ok {
		return p.Name
	}
	for _, g := range m.agents.Groups {
		if g.Found && g.ProjectID == id {
			return g.ProjectName
		}
	}
	for _, p := range m.agents.CodexPanes {
		if p.Found && p.ProjectID == id {
			return p.ProjectName
		}
	}
	for _, p := range m.host.ProjectTrees() { // before the first poll has read the list
		if p.ID == id && p.Name != "" {
			return p.Name
		}
	}
	return filepath.Base(m.projectFolder(id))
}
