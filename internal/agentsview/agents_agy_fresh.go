package agentsview

import (
	"context"
	"errors"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// AntigravityFresh is what StartAntigravityFresh started: the agent, and
// whether its first message went with the start (its identity's prompt,
// Prompted; a lead's first message, Greeted), cut to fit (PromptCut), and
// which of its rules and project lines did not fit (LinesCut).
type AntigravityFresh struct {
	Started   tmuxdesk.Started
	Prompted  bool
	Greeted   bool
	PromptCut bool
	LinesCut  string
}

// StartAntigravityFresh starts a stopped Antigravity agent again in dir under
// name, in a NEW Antigravity conversation (no --conversation): :close
// (internal/app/close.go) uses it once the agent has done Arbor's wrap-up and
// was stopped the way :restart stops one. It is ResumeAgent's start of an
// Antigravity agent with the conversation left out: the same model and effort
// its record keeps, the same permission choice (skip is the caller's, from the
// agent's own record), and the same name and tmux start
// (tmuxdesk.Desk.RestoreRecorded). Its identity's prompt goes with the start
// as its --prompt-interactive argument, as at an identity start; greeting, a
// lead's first message after its close, goes after it (the prompt cut to
// leave it room), or alone. An identity that can't be used now (gone, or no
// longer an Antigravity identity) starts nothing, so the agent stays as the
// stop left it, unless the close said so before it stopped the agent
// (WithIdentityLost). The new conversation is learned the way any Antigravity
// agent's is, never the old one (the caller keeps it among the record's
// earlier ones).
func (m *State) StartAntigravityFresh(ctx context.Context, dir, name string, skip bool, greeting string) (AntigravityFresh, error) {
	return m.StartScreenFresh(ctx, programs.ByID(programs.IDAntigravity), dir, name, skip, greeting)
}

func (m *State) StartScreenFresh(ctx context.Context, k programs.Kind, dir, name string, skip bool, greeting string) (AntigravityFresh, error) {
	program := k.Program
	if why := m.tmuxRefusalFor(program); why != "" {
		return AntigravityFresh{}, tmuxdesk.NothingStarted(errors.New(why))
	}
	if dir == "" || name == "" {
		return AntigravityFresh{}, tmuxdesk.NothingStarted(errors.New("Arbor doesn't know the agent's folder or name"))
	}
	opts := tmuxdesk.StartOptions{Program: program, Name: tmuxdesk.SanitizeName(name), Dir: dir, SkipPermissions: skip}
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
	first, cut := "", false
	if r.Role != "" {
		role, problem := m.resolveRoleOn(r.Role, k.ID)
		if problem == "" {
			text, c, err := readPromptFor(program, role.PromptFile)
			if err != nil {
				problem = "its prompt can't be read (" + common.CleanLine(err.Error(), 80) + ")"
			}
			first, cut = text, c
		}
		if problem != "" && !identityLostIn(ctx) {
			return AntigravityFresh{}, tmuxdesk.NothingStarted(errors.New("its identity " + common.CleanLine(r.Role, 30) + " can't be used now: " + common.CleanLine(problem, 100)))
		}
	}
	first, cut = m.placedIdentity(opts, "", r.Role, first, cut, startPos{})
	out := AntigravityFresh{Prompted: first != "", Greeted: greeting != "", PromptCut: cut}
	if greeting != "" {
		var c bool
		first, c = withGreeting(first, greeting)
		out.PromptCut = out.PromptCut || c
	}
	if first != "" {
		opts.Args = []string{first}
	}
	asked, self := m.ownRecord(opts.ProjectID, opts.Name)
	opts.Name = m.nameFreerAsked()(opts.Name, asked, startOwnerOf(opts.ProjectID, self))
	m.backToPlainName(&opts, asked, self)
	m.givenNamesAgain(&opts, asked, self)
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	briefedOpts, left, linesCut := m.briefedCut(opts, "", startPos{handover: HandoverIn(ctx)})
	out.LinesCut = linesCut
	st, _, err := m.startAgain()(tmuxdesk.WithoutAttempt(ctx), briefedOpts, 0)
	if err != nil {
		return out, startFailed(err)
	}
	m.holdRulesLeft(st.Pane, st.PID, left)
	m.notes.add(name, notedOf(st), false)
	m.noteTold(nil, false, opts, "", st, startPos{}, linesCut)
	out.Started = st
	return out, nil
}
