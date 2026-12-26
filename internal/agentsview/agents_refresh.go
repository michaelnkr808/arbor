package agentsview

import (
	"context"
	"errors"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// SetBackgroundCommands replaces how the background commands under a Claude
// process are read (for another package's tests, which have no such process)
// and returns the function that puts the real reader back.
func SetBackgroundCommands(f func(pid int) ([]string, error)) (restore func()) {
	old, oldWithout, oldServed, oldHosted := backgroundCommandsOf, backgroundCommandsWithout, backgroundCommandsServed, backgroundCommandsHosted
	backgroundCommandsOf = f
	backgroundCommandsWithout = func(pid int, _ func(string) bool) ([]string, error) { return f(pid) }
	backgroundCommandsServed = func(pid int, _ func(string, string) bool) ([]string, error) { return f(pid) }
	backgroundCommandsHosted = func(pid int, _ func(string, string) bool) ([]string, error) { return f(pid) }
	return func() {
		backgroundCommandsOf, backgroundCommandsWithout, backgroundCommandsServed, backgroundCommandsHosted = old, oldWithout, oldServed, oldHosted
	}
}

// StartFresh starts a stopped Claude agent again in dir under name, as a NEW
// conversation (no --resume): :close (internal/app/close.go) uses it once
// the agent has run /close and was stopped the way :restart stops one.
// It is ResumeAgent's start with the conversation left out: the same skip
// (only when Arbor recorded it for this agent: skip is what its record in the
// project keeps, so it holds after Arbor was quit and opened again, or what
// this run's start record says), identity (its prompt,
// effort, permission mode and model, given back by giveRoleBack), the same
// brief and position lines (briefed), and the same tmux start
// (tmuxdesk.Desk.RestoreRecorded, so a leftover shell under its name is
// reused and it keeps its name). The new conversation is named --name with the
// agent's own name, so its row keeps that name and the other agents message it
// by it (nameAsAgent, agents_restore.go); a title Claude Code made up, or a
// /rename of the old conversation, is not carried over. The old conversation's transcript is not
// touched.
func (m *State) StartFresh(ctx context.Context, dir, name string, skip bool) (tmuxdesk.Started, error) {
	return m.StartFreshAs(ctx, dir, name, skip, "")
}

// SessionIDKnown reports whether the claude Arbor starts takes --session-id
// (tmuxdesk.Desk.KnowsSessionID: its help, read once per run). A var so tests
// stand in for it: no test runs a real claude.
var SessionIDKnown = func(ctx context.Context, d *tmuxdesk.Desk) bool {
	return d != nil && d.KnowsSessionID(ctx)
}

// StartFreshAs is StartFresh with the new conversation's id given by Arbor
// (claude --session-id id; tmuxdesk.NewSessionID makes one), "" for Claude
// Code's own: :close gives one, so the agent's record knows its new
// conversation from the start, before any look at the agents lists it. The
// id is given only when claude takes the flag (SessionIDKnown); the answer's
// SessionID says which id was given, "" for none.
func (m *State) StartFreshAs(ctx context.Context, dir, name string, skip bool, id string) (tmuxdesk.Started, error) {
	if id != "" && !SessionIDKnown(ctx, m.desk) {
		id = ""
	}
	program := tmuxdesk.ProgramClaude
	if why := m.tmuxRefusalFor(program); why != "" {
		return tmuxdesk.Started{}, errors.New(why)
	}
	if dir == "" || name == "" {
		return tmuxdesk.Started{}, errors.New("Arbor doesn't know the agent's folder or name")
	}
	opts := tmuxdesk.StartOptions{Program: program, Name: tmuxdesk.SanitizeName(name), Dir: dir, SkipPermissions: skip, SessionID: id}
	// skip comes from the caller alone (:close passes the agent's own node's
	// record), never from anything found by name.
	if st, ok := m.agents.Started[name]; ok {
		// Its session is tagged with its project again, as its first start
		// did: a record follows a relaunched agent only in a session with its
		// project's tag (agents_repair.go launchedForAgent).
		opts.ProjectID = st.ProjectID
	}
	if opts.ProjectID == "" {
		opts.ProjectID = m.projectOfDir(dir) // no record (Arbor was started again): the folder says
	}
	if opts.ProjectID == "" {
		opts.ProjectID = m.roles.projectOfSession(opts.Name, "")
	}
	own, lost := "", ""
	if r, ok := m.roles.get(opts.Name); ok {
		lost = m.giveRoleBack(&opts, r)
		ctx = m.modelNow(ctx, &opts, r.Role, r.ModelFrom, r.Shown)
		own = r.Name
	}
	keepModeOf(ctx, &opts)
	m.barSkip(ctx, &opts, lost)
	asked, self := m.ownRecord(opts.ProjectID, opts.Name)                                // its project's record, under the name it had, before it may change
	opts.Name = m.nameFreerAsked()(opts.Name, asked, startOwnerOf(opts.ProjectID, self)) // its own name, unless another record holds it too (agent-tracking.md, "Names a record keeps")
	m.backToPlainName(&opts, asked, self)                                                // agents_restore.go
	m.givenNamesAgain(&opts, asked, self)
	nameAsAgent(&opts, own)
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	briefedOpts, left := m.briefedFresh(ctx, opts)
	st, _, err := m.startAgain()(ctx, briefedOpts, 0)
	if err != nil {
		return tmuxdesk.Started{}, startFailed(err)
	}
	m.holdRulesLeft(st.Pane, st.PID, left)
	m.notes.add(name, notedOf(st), false) // :close logs the note itself
	st.SessionID = id
	return st, nil
}
