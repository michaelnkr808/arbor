package agentsview

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

// CodexFresh is what StartCodexFresh started: the agent, the report its
// start gave it (tmuxdesk.Report: the new conversation's id comes with the
// agent's own report after its first turn, as at any Codex start), and
// whether a first message was typed: its identity's prompt (Prompted), the
// lead's first message (Greeted), or both in one; PromptErr when the typing
// failed, PromptCut when the prompt was cut to fit.
type CodexFresh struct {
	Started   tmuxdesk.Started
	Report    tmuxdesk.Report
	Prompted  bool
	Greeted   bool
	Handed    bool
	PromptCut bool
	LinesCut  string
	PromptErr error
}

// StartCodexFresh starts a stopped Codex agent again in dir under name, as a
// NEW Codex conversation (no resume): :close (internal/app/close.go) uses it
// once the agent has done Arbor's wrap-up and was stopped the way :restart
// stops one. It is ResumeAgent's start of a Codex agent with the
// conversation left out: the same model and effort its record keeps, the
// same permission choice (skip is the caller's, from the agent's own record;
// otherwise Codex's own sandbox, launchBack), the same name and tmux start
// (tmuxdesk.Desk.RestoreRecorded), and a report of its own, as every Codex
// start gets (oldReport, the report its last start gave it, is dropped once
// the new one runs: tmuxdesk.WithOldReport). Its identity comes back the way
// a Codex identity start gives it: the identity's prompt typed as the first
// message once Codex shows its input line (SendFirstMessage). greeting, a
// lead's first message after its close, goes in the same first message,
// after the identity's prompt (cut to leave it room), or alone. An identity
// that can't be used now (gone, or no longer a Codex identity) starts
// nothing, so the agent stays as the stop left it, unless the close said so
// before it stopped the agent (WithIdentityLost).
func (m *State) StartCodexFresh(ctx context.Context, dir, name string, skip bool, oldReport, greeting string) (CodexFresh, error) {
	program := tmuxdesk.ProgramCodex
	if why := m.tmuxRefusalFor(program); why != "" {
		return CodexFresh{}, tmuxdesk.NothingStarted(errors.New(why))
	}
	if dir == "" || name == "" {
		return CodexFresh{}, tmuxdesk.NothingStarted(errors.New("Arbor doesn't know the agent's folder or name"))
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
		role, problem := m.resolveRoleOn(r.Role, programs.IDCodex)
		if problem == "" {
			text, c, err := readPromptFor(tmuxdesk.ProgramCodex, role.PromptFile)
			if err != nil {
				problem = "its prompt can't be read (" + common.CleanLine(err.Error(), 80) + ")"
			}
			first, cut = text, c
		}
		if problem != "" && !identityLostIn(ctx) {
			return CodexFresh{}, tmuxdesk.NothingStarted(errors.New("its identity " + common.CleanLine(r.Role, 30) + " can't be used now: " + common.CleanLine(problem, 100)))
		}
	}
	asked, self := m.ownRecord(opts.ProjectID, opts.Name)
	opts.Name = m.nameFreerAsked()(opts.Name, asked, startOwnerOf(opts.ProjectID, self))
	m.backToPlainName(&opts, asked, self)
	m.givenNamesAgain(&opts, asked, self)
	ctx, cancel := context.WithTimeout(ctx, m.host.StartTimeout()+30*time.Second)
	defer cancel()
	out := CodexFresh{PromptCut: cut}
	ctx = tmuxdesk.WithReportSink(tmuxdesk.WithoutAttempt(ctx), &out.Report)
	if oldReport != "" {
		ctx = tmuxdesk.WithOldReport(ctx, oldReport)
	}
	briefedOpts, left := m.briefed(opts, "")
	first, out.PromptCut = m.placedIdentity(opts, "", r.Role, first, cut, startPos{})
	identity, plain := first, first == "" && greeting == ""
	pos := startPos{handover: HandoverIn(ctx)}
	out.Handed = pos.handover != ""
	rules, lines, typedLeft, _ := m.projectParts(opts, "", m.TeamOn(), pos)
	switch {
	case plain && lines == "":
		rules = ""
	case plain && !out.Handed:
		lines += " " + thenWait
	}
	joinCut := ""
	if !plain || lines != "" {
		left = firstText(left, typedLeft)
		first, joinCut = joinPromptParts(identity, rules, lines)
	}
	kept := len(first)
	if greeting != "" {
		var c bool
		first, c = withGreeting(first, greeting)
		if c {
			kept = len(first) - len(greeting) - 1
		}
	}
	message := NewFirstMessage(joinWhole(" ", identity, rules, lines, greeting))
	message.typed, message.lines, message.former = first, plain, []string{tmuxdesk.SanitizeName(name)}
	ctx = WithFirstMessage(ctx, message)
	st, _, err := m.startAgain()(ctx, briefedOpts, 0)
	if err != nil {
		return out, startFailed(err)
	}
	m.holdRulesLeft(st.Pane, st.PID, left)
	m.notes.add(name, notedOf(st), false)
	out.Started = st
	out.Prompted, out.Greeted = identity != "", greeting != ""
	identityCut, linesCut := cutKindAt(identity, rules, lines, kept)
	linesCut = handoverCut(firstText(linesCut, joinCut), lines, pos.handover)
	out.PromptCut, out.LinesCut = out.PromptCut || identityCut, linesCut
	m.noteTold(message, first != "", opts, "", st, startPos{}, linesCut)
	if first != "" {
		out.PromptErr = m.typeFirst(ctx, message, st.Name)
	}
	return out, nil
}

// withGreeting is a first message of prompt and then greeting, within what
// one typing carries (tmuxdesk.MaxSendBytes): the prompt is cut to leave the
// greeting room, and cut says it was.
func withGreeting(prompt, greeting string) (text string, cut bool) {
	if prompt == "" {
		return greeting, false
	}
	room := tmuxdesk.MaxSendBytes - len(greeting) - 1
	if len(prompt) > room {
		prompt, cut = prompt[:max(0, room)], true
		for prompt != "" && !utf8.ValidString(prompt) {
			prompt = prompt[:len(prompt)-1]
		}
	}
	return prompt + " " + greeting, cut
}

// typeCodexPrompt types an identity's prompt into the new Codex agent of
// session as its first message (tmuxdesk.Desk.SendFirstMessage). Tests stand
// in for it with SetCodexPromptTyper.
func (m *State) typeCodexPrompt(ctx context.Context, session, text string) error {
	if f := m.agents.codexPrompt; f != nil {
		return f(ctx, session, text)
	}
	if m.desk == nil {
		return tmuxdesk.ErrNotInstalled
	}
	callCtx, cancel := context.WithTimeout(ctx, CodexComposerWait+m.desk.SettleDelay+callTimeout)
	defer cancel()
	return m.desk.SendFirstMessage(callCtx, session, text, CodexComposerWait)
}

// SetCodexPromptTyper replaces how StartCodexFresh types an identity's
// prompt (tests: no real Codex is typed into).
func (m *State) SetCodexPromptTyper(f func(ctx context.Context, session, text string) error) {
	m.agents.codexPrompt = f
}
