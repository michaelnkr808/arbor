package agentsview

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// This file is what the inbox's Requests group and its retirement flags
// (internal/app/inbox_requests.go) need from the Agents view: starting an
// approved specialist through the very start c uses, and the specialists'
// rows with whether each is doing something.

// SpecialistStart is an approved request for a specialist.
type SpecialistStart struct {
	RequestID string
	Attempt   string // the approve's token (workspace.BeginApprove)
	ProjectID string
	Craft     string // the identity it starts as
	Name      string // its tmux session name
	Program   string
	Model     string
	Picked    bool
}

// StartSpecialist starts an approved specialist in its project's folder (not
// a new worktree) as its identity, with the identity's model, effort and permission
// (the start c makes for an identity, ^F in the project folder). The result
// comes back as AgentStartedMsg with SpecialistRequest set; HandleAgentStarted
// then marks it a specialist of the project and records the outcome. The
// mark is written only after the start worked, so the start itself composes
// the prompt as a specialist's (startAgentAs), and a failed start leaves no mark. The
// string is why it can't start ("" when the command was made).
func (m *State) StartSpecialist(s SpecialistStart) (tea.Cmd, string) {
	ws := m.host.Workspace()
	p, ok, err := ws.ProjectByID(s.ProjectID)
	switch {
	case err != nil:
		return nil, "The project list can't be read: " + common.CleanLine(err.Error(), 80)
	case !ok || p.IsPersonal() || p.Path == "":
		return nil, "That project is gone"
	case !tmuxdesk.ValidName(s.Name):
		return nil, "The request names an agent Arbor can't start"
	}
	role, err := ws.RequestCraft(s.Craft)
	if err != nil {
		return nil, common.CleanLine(err.Error(), 120)
	}
	target := startTarget{Id: p.ID, Name: p.Name, Dir: p.Path}
	if why := m.pickerRefusalFor(target); why != "" {
		return nil, why
	}
	program := workspace.SpecialistProgram(role, s.Program)
	if program == "" {
		return nil, common.CleanLine(role.Name, 24) + " runs on any program and the request names none: open the request (Enter) and y there asks for its program and model"
	}
	if !slices.Contains(workspace.RoleBackends(), program) {
		return nil, "The request names a program Arbor can't start: " + common.CleanLine(program, 30)
	}
	if why := workspace.CheckProgramModel(program, s.Model); s.Model != "" && why != "" {
		return nil, "The request's model " + common.CleanLine(s.Model, 60) + " can't go to " + programs.ByID(program).Name + ": " + why
	}
	c := AgentChoice{Kind: choiceRole, Role: role, Target: target, onProgram: program, Model: s.Model, ModelSet: s.Picked || s.Model != ""}
	opts, problem := m.AgentOptions(c, s.Name)
	if k := programs.ByProgram(opts.Program); problem == "" && (k.IsOpenCode() || programs.ByID(program).IsOpenCode()) {
		k = programs.ByID(programs.IDOpenCode)
		problem = common.CleanLine(role.Name, 24) + " is an OpenCode identity, and " + k.Warning + ": only you start one, from the picker (c)"
		if role.ProgramOr("") != k.ID {
			problem = "OpenCode agents are started by you only, from the picker (c), since " + k.Warning
		}
	}
	if problem == "" {
		problem = m.tmuxRefusalFor(opts.Program)
	}
	if problem != "" {
		return nil, problem
	}
	first, cut, problem := takeCodexPrompt(&opts)
	if problem != "" {
		return nil, problem
	}
	m.agents.StartingAgent = true
	id, attempt := s.RequestID, s.Attempt
	start := m.startAgentAt(opts, p.ID, first, cut, roleOf(c), startPos{specialist: true, request: id, attempt: attempt, shown: s.Picked}, nil)
	return func() tea.Msg {
		msg, _ := start().(AgentStartedMsg)
		msg.SpecialistRequest, msg.SpecialistAttempt = id, attempt
		return msg
	}, ""
}

// AgentNameUse is a check, safe to run in a command, of whether an agent
// called name runs now: a tmux session has that name. It is the "live" half of
// workspace.NameTaken, the one rule for a taken name. What can be brought back
// under a name (a paused or stopped record) is read from the saved trees there,
// and a finished agent's Recent card holds nothing, so no row of the list is
// looked at.
func (m *State) AgentNameUse() func(name string) (bool, error) {
	desk, ctx := m.desk, m.agents.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return func(name string) (bool, error) {
		if desk == nil {
			return false, nil
		}
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		sessions, err := desk.Sessions(c)
		if err != nil {
			return false, err
		}
		for _, s := range sessions {
			if workspace.SameAgentName(s.Name, name) {
				return true, nil
			}
		}
		return false, nil
	}
}

// ownedAgent is one listed agent that Arbor started: the names it shows, and
// the project its start record or marks name next to the project of its
// folder (a linked worktree counts as its repository).
type ownedAgent struct {
	names   []string
	project string // tracking.ProjectOf: the project it belongs to
	folder  string // the project of the folder it runs in
}

// ownedBy reports whether one of the listed agents Arbor started is called
// name and belongs to the project, in the project's folder or a worktree.
func ownedBy(listed []ownedAgent, projectID, name string) bool {
	for _, o := range listed {
		if o.project != projectID || o.folder != projectID {
			continue
		}
		for _, n := range o.names {
			if n != "" && workspace.SameAgentName(n, name) {
				return true
			}
		}
	}
	return false
}

// paneStartedHere reports whether a pane of the tmux session called name
// carries the @arbor-project mark of the project (Arbor set it when it started
// the session), was started in a folder of that project (folderProject names
// a folder's project, "" for none), and is a live pane: its process is in the
// process table (alive), so a dead pane left in a session counts for nothing.
func paneStartedHere(owners map[int]tmuxdesk.PaneOwner, projectID, name string, folderProject func(dir string) string, alive func(pid int) bool) bool {
	for pid, o := range owners {
		if alive(pid) && o.Project == projectID && o.StartPath != "" && workspace.SameAgentName(o.Session, name) && folderProject(o.StartPath) == projectID {
			return true
		}
	}
	return false
}

// AgentStartedHere is a check, safe to run in a command, of whether the
// agent called name that runs is the one Arbor started for that project: it
// runs in the project's folder (or one of its worktrees), and either Arbor's
// own record of the start (the journal, the marks, the record it is bound to)
// or the @arbor-project mark of its tmux session says Arbor started it in
// that project. An agent of the name anywhere else, or one Arbor did not
// start, is not it. It is what a lost start needs before the owner's y
// records the agent as the project's specialist (workspace.BeginApprove).
func (m *State) AgentStartedHere() func(projectID, name string) (bool, error) {
	var listed []ownedAgent
	f := m.readWhoFacts()
	for _, s := range m.agents.Sessions {
		if f.ix.Stopped(s.ID) {
			continue
		}
		w := m.whoOf(f, s)
		if !w.startedByArbor() {
			continue
		}
		o := ownedAgent{project: w.project, folder: m.agents.autoGroups[s.ID].ProjectID}
		o.names = append(o.names, m.tmuxNameOf(s.ID), m.nameOf(w, s))
		listed = append(listed, o)
	}
	desk, ctx, ws := m.desk, m.agents.Ctx, m.host.Workspace()
	if ctx == nil {
		ctx = context.Background()
	}
	return func(projectID, name string) (bool, error) {
		if ownedBy(listed, projectID, name) {
			return true, nil
		}
		if desk == nil {
			return false, nil
		}
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		owners, err := desk.PaneOwnerInfo(c)
		if err != nil {
			return false, err
		}
		parents, err := desk.ParentTable(c)
		if err != nil {
			return false, err
		}
		return paneStartedHere(owners, projectID, name, func(dir string) string {
			if p, ok, err := projectForDir(ws, dir); err == nil && ok {
				return p.ID
			}
			return ""
		}, func(pid int) bool { _, ok := parents[pid]; return ok }), nil
	}
}

// MarkStartedSpecialist marks an agent a specialist of its project when a
// stale approve turned out to have started it (workspace.BeginApprove). It
// runs off the UI thread: the result comes back as SpecialistMarkedMsg.
func (m *State) MarkStartedSpecialist(projectID, name string) tea.Cmd {
	ws := m.host.Workspace()
	return func() tea.Msg {
		err := ws.AddSpecialist(projectID, name)
		return SpecialistMarkedMsg{ProjectID: projectID, Name: name, Err: err}
	}
}

// SpecialistMarkedMsg is the end of marking a started specialist: the
// project is read again, and Note (when set) is said.
type SpecialistMarkedMsg struct {
	ProjectID, Name, Note string
	Err                   error
}

func (m *State) handleSpecialistMarked(msg SpecialistMarkedMsg) {
	m.reloadProjectInMemory(msg.ProjectID)
	switch {
	case msg.Err != nil:
		m.host.SetNotice(common.CleanLine(msg.Name, common.MaxTitleRunes) + " runs, but it was not marked a specialist (" + common.CleanLine(msg.Err.Error(), 80) + ")")
	case msg.Note != "":
		m.host.SetNotice(msg.Note)
	}
}

// finishSpecialist runs after the start of an approved specialist, in a
// command (it takes the requests lock and writes projects.json): it marks the
// agent a specialist of its project and records the outcome, by the same
// approve attempt only, or puts the request back to waiting when the start
// failed. A start tmux gave another name than the one approved (the name was
// taken between the check and the start) is said loudly.
func (m *State) finishSpecialist(msg AgentStartedMsg) tea.Cmd {
	ws := m.host.Workspace()
	now := m.QuietNow(time.Time{})
	project := common.CleanLine(m.projectNameOf(msg.ProjectID), 30)
	return func() tea.Msg {
		if msg.Err != nil && msg.late {
			return SpecialistMarkedMsg{ProjectID: msg.ProjectID, Name: msg.Name}
		}
		if msg.Err != nil {
			r, _ := ws.AbandonApprove(msg.SpecialistRequest, msg.SpecialistAttempt, "the start failed: "+msg.Err.Error())
			return SpecialistMarkedMsg{ProjectID: msg.ProjectID, Name: msg.Name, Note: InstalledNotStarted(r, msg.Err.Error())}
		}
		note := "Started " + common.CleanLine(msg.Name, common.MaxTitleRunes) + " as a specialist of " + project
		var problems []string
		if msg.Requested != "" && msg.Name != msg.Requested {
			problems = append(problems, "under the name "+common.CleanLine(msg.Name, common.MaxTitleRunes)+", NOT "+common.CleanLine(msg.Requested, common.MaxTitleRunes)+" as approved: that name was taken meanwhile")
		}
		err := ws.AddSpecialist(msg.ProjectID, msg.Name)
		if err != nil {
			problems = append(problems, "it was not marked a specialist ("+common.CleanLine(err.Error(), 80)+")")
		}
		if ferr := ws.FinishApprove(msg.SpecialistRequest, msg.SpecialistAttempt, msg.Name, now); ferr != nil {
			problems = append(problems, "the request could not be updated ("+common.CleanLine(ferr.Error(), 80)+")")
		}
		if len(problems) > 0 {
			note += ", but " + strings.Join(problems, "; ")
		}
		note = workspace.WithRulesLeft(note, common.CleanLine(msg.Name, common.MaxTitleRunes), msg.RulesLeft)
		return SpecialistMarkedMsg{ProjectID: msg.ProjectID, Name: msg.Name, Note: note}
	}
}

// InstalledNotStarted is the notice for a new specialist whose identity went
// into roles/ while the specialist did not start: both facts, and how the
// lead asks again. It is "" for any other request.
func InstalledNotStarted(r workspace.Request, why string) string {
	if r.Kind != workspace.RequestNewSpecialist || r.State != workspace.RequestInstalled || r.Installed == "" {
		return ""
	}
	return "Installed the identity " + common.CleanLine(r.Craft, 30) + " as roles/" + common.CleanLine(r.Installed, 40) +
		", but " + common.CleanLine(r.Name, common.MaxTitleRunes) + " did not start: " + common.CleanLine(why, 100) +
		". The identity stays; the lead can ask again without --file"
}

// SpecialistRow is one specialist on the list, for the retirement flags.
type SpecialistRow struct {
	Key       string // the row key
	Name      string // the name it is a specialist under
	TmuxName  string
	ProjectID string
	Project   string
	// Running is false for a paused agent or one a restart stopped (it has
	// nothing to retire); Active is true while it works, needs you, or has
	// workers of its own still going.
	Running, Active bool
	// Cwd and SessionID are its folder and Claude Code conversation id (""
	// when not known), for the time its transcript last changed.
	Cwd, SessionID string
}

// SpecialistRows are the local specialists of every project, folds ignored.
func (m *State) SpecialistRows() []SpecialistRow {
	names := map[string]string{}
	var out []SpecialistRow
	rows := m.agentRowsWith(false)
	for _, r := range rows {
		if r.Head && r.Remote == nil {
			names[r.ProjectID] = r.Name
		}
	}
	for _, r := range rows {
		if r.Remote != nil || !m.IsSpecialist(r) {
			continue
		}
		active := r.Rank == RankWorking || r.Rank == RankNeedsYou
		if r.Session != nil && m.liveWorkers(r.Session.ID) > 0 {
			active = true
		}
		row := SpecialistRow{
			Key: r.Key, Name: leadAgentName(r), TmuxName: r.TmuxName, ProjectID: r.ProjectID, Project: names[r.ProjectID],
			Running: r.NodeID == "", Active: active,
		}
		if r.Session != nil {
			row.Cwd, row.SessionID = r.Session.Cwd, r.Session.SessionID
		}
		out = append(out, row)
	}
	return out
}

// errNoAgent is what PauseSpecialist says when the row is gone.
var errNoAgent = errors.New("that agent is not on the list any more")

// SpecialistRowFor is the specialist row with this key, or why there is none.
func (m *State) SpecialistRowFor(key string) (SpecialistRow, error) {
	for _, s := range m.SpecialistRows() {
		if s.Key == key {
			return s, nil
		}
	}
	return SpecialistRow{}, errNoAgent
}
