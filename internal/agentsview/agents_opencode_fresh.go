package agentsview

import (
	"context"
	"errors"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func (m *State) StartOpenCodeFresh(ctx context.Context, dir, name, id string) (tmuxdesk.Started, error) {
	k := programs.ByID(programs.IDOpenCode)
	if why := m.tmuxRefusalFor(k.Program); why != "" {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(errors.New(why))
	}
	if dir == "" || name == "" {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(errors.New("Arbor doesn't know the agent's folder or name"))
	}
	if !tmuxdesk.OpenCodeSessionID(id) {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(errors.New("Arbor has no new session id for it"))
	}
	opts := tmuxdesk.StartOptions{Program: k.Program, Name: tmuxdesk.SanitizeName(name), Dir: dir, SessionID: id}
	if st, ok := m.agents.Started[name]; ok {
		opts.ProjectID = st.ProjectID
	}
	if opts.ProjectID == "" {
		opts.ProjectID = m.projectOfDir(dir)
	}
	if opts.ProjectID == "" {
		opts.ProjectID = m.roles.projectOfSession(opts.Name, "")
	}
	r, _ := m.roles.get(opts.Name)
	launchBack(&opts, r.Model, r.Effort)
	m.openCodeIdentityBack(&opts, r.Role, r.ModelFrom)
	ctx = m.modelNow(ctx, &opts, r.Role, r.ModelFrom, r.Shown)
	asked, self := m.ownRecord(opts.ProjectID, opts.Name)
	opts.Name = m.nameFreerAsked()(opts.Name, asked, startOwnerOf(opts.ProjectID, self))
	m.backToPlainName(&opts, asked, self)
	m.givenNamesAgain(&opts, asked, self)
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	briefedOpts, left := m.briefedFresh(ctx, opts)
	briefedOpts, err := tmuxdesk.WithFirstTurn(briefedOpts, firstTurnIn(ctx))
	if err != nil {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(err)
	}
	st, _, err := m.startAgain()(linesOnly(tmuxdesk.WithoutAttempt(ctx), opts, briefedOpts), briefedOpts, 0)
	if err != nil {
		return tmuxdesk.Started{}, startFailed(err)
	}
	m.holdRulesLeft(st.Pane, st.PID, left)
	m.notes.add(name, notedOf(st), false)
	if st.SessionID == "" {
		st.SessionID = id
	}
	return st, nil
}
