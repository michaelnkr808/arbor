package agentsview

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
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
}

// StartSpecialist starts an approved specialist in its project's folder (not
// a new worktree) as its craft, with the craft's model, effort and permission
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
	c := AgentChoice{Kind: choiceRole, Role: role, Target: target}
	opts, problem := m.AgentOptions(c, s.Name)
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
	start := m.startAgentAs(opts, p.ID, first, cut, roleOf(c), true)
	id, attempt := s.RequestID, s.Attempt
	return func() tea.Msg {
		msg, _ := start().(AgentStartedMsg)
		msg.SpecialistRequest, msg.SpecialistAttempt = id, attempt
		return msg
	}, ""
}

// AgentNameUse is a check, safe to run in a command, of whether an agent
// called name exists now: a row on the list (any project) or a tmux session.
func (m *State) AgentNameUse() func(name string) (bool, error) {
	var listed []string
	for _, r := range m.agentRowsWith(false) {
		if r.Remote == nil && r.Key != "" && !r.Head && !r.Header {
			listed = append(listed, r.TmuxName, r.Name)
		}
	}
	desk, ctx := m.desk, m.agents.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return func(name string) (bool, error) {
		for _, n := range listed {
			if n != "" && workspace.SameAgentName(n, name) {
				return true, nil
			}
		}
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
		if msg.Err != nil {
			_ = ws.AbandonApprove(msg.SpecialistRequest, msg.SpecialistAttempt, "the start failed: "+msg.Err.Error())
			return SpecialistMarkedMsg{ProjectID: msg.ProjectID, Name: msg.Name}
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
		return SpecialistMarkedMsg{ProjectID: msg.ProjectID, Name: msg.Name, Note: note}
	}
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
