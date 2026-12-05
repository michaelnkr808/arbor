package agentsview

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// SetBackgroundCommands replaces how the background commands under a Claude
// process are read (for another package's tests, which have no such process)
// and returns the function that puts the real reader back.
func SetBackgroundCommands(f func(pid int) ([]string, error)) (restore func()) {
	old := backgroundCommandsOf
	backgroundCommandsOf = f
	return func() { backgroundCommandsOf = old }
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
	program := tmuxdesk.ProgramClaude
	if why := m.tmuxRefusalFor(program); why != "" {
		return tmuxdesk.Started{}, errors.New(why)
	}
	if dir == "" || name == "" {
		return tmuxdesk.Started{}, errors.New("Arbor doesn't know the agent's folder or name")
	}
	opts := tmuxdesk.StartOptions{Program: program, Name: tmuxdesk.SanitizeName(name), Dir: dir, SkipPermissions: skip}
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
	own := ""
	if r, ok := m.roles.get(opts.Name); ok {
		m.giveRoleBack(&opts, r)
		own = r.Name
	}
	opts.Name = m.nameFreer()(opts.Name, true) // its own name, unless another record holds it too (agent-tracking.md, "Names a record keeps")
	m.backToPlainName(&opts)                   // agents_restore.go
	nameAsAgent(&opts, own)
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	st, _, err := m.startAgain()(ctx, m.briefed(opts, ""), 0)
	if err != nil {
		return tmuxdesk.Started{}, fmt.Errorf("the agent did not start: %w", err)
	}
	m.notes.add(name, startNoted{Name: st.Name, Note: st.Note, Left: st.Left, Why: st.LeftWhy}, false) // :close logs the note itself
	return st, nil
}
