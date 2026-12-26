package agentsview

import (
	"context"
	"errors"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func (m *State) StartGrokFresh(ctx context.Context, dir, name, id string) (tmuxdesk.Started, error) {
	k := programs.ByID(programs.IDGrok)
	if why := m.tmuxRefusalFor(k.Program); why != "" {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(errors.New(why))
	}
	if dir == "" || name == "" {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(errors.New("Arbor doesn't know the agent's folder or name"))
	}
	if !tmuxdesk.NamedSessionID(k, id) {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(errors.New("Arbor has no new session id for it"))
	}
	opts := tmuxdesk.StartOptions{Program: k.Program, Name: tmuxdesk.SanitizeName(name), Dir: dir, SessionID: id, SkipPermissions: skipIn(ctx)}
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
	ctx = m.modelNow(ctx, &opts, r.Role, r.ModelFrom, r.Shown)
	promptCut := false
	if r.Role != "" {
		role, problem := m.resolveRoleOn(r.Role, k.ID)
		text := ""
		if problem == "" {
			var err error
			if text, promptCut, err = readPromptFor(k.Program, role.PromptFile); err != nil {
				problem = "its prompt can't be read (" + common.CleanLine(err.Error(), 80) + ")"
			}
		}
		if problem != "" && !identityLostIn(ctx) {
			return tmuxdesk.Started{}, tmuxdesk.NothingStarted(errors.New("its identity " + common.CleanLine(r.Role, 30) + " can't be used now: " + common.CleanLine(problem, 100)))
		}
		if text, promptCut = m.placedIdentity(opts, "", r.Role, text, promptCut, startPos{}); text != "" {
			opts.Args = []string{text}
		}
	}
	asked, self := m.ownRecord(opts.ProjectID, opts.Name)
	opts.Name = m.nameFreerAsked()(opts.Name, asked, startOwnerOf(opts.ProjectID, self))
	m.backToPlainName(&opts, asked, self)
	m.givenNamesAgain(&opts, asked, self)
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	briefedOpts, left, linesCut := m.briefedCut(opts, "", startPos{handover: HandoverIn(ctx)})
	briefedOpts, err := tmuxdesk.WithFirstTurn(briefedOpts, firstTurnIn(ctx))
	if err != nil {
		return tmuxdesk.Started{}, tmuxdesk.NothingStarted(err)
	}
	st, _, err := m.startAgain()(tmuxdesk.WithoutAttempt(ctx), briefedOpts, 0)
	if err != nil {
		return tmuxdesk.Started{}, startFailed(err)
	}
	tellStartCut(ctx, FirstMessageCut(promptCut, linesCut))
	m.holdRulesLeft(st.Pane, st.PID, left)
	m.notes.add(name, notedOf(st), false)
	m.noteTold(nil, false, opts, "", st, startPos{}, linesCut)
	if st.SessionID == "" {
		st.SessionID = id
	}
	return st, nil
}
