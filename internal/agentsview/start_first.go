package agentsview

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type FirstMessage struct {
	text, token string
	typed       string // the part of text one typing carries, when it is not simply its start
	ws          *workspace.Workspace
	OnNote      func()
	keeps       bool
	told        func()
	late        func()
	older       func()
	former      []string
	lines       bool
	book        *startBook
	stays       bool
	to          workspace.HeldMessage
}

type firstMessageKey struct{}

func NewFirstMessage(text string) *FirstMessage { return &FirstMessage{text: text} }

func WithFirstMessage(ctx context.Context, f *FirstMessage) context.Context {
	return context.WithValue(ctx, firstMessageKey{}, f)
}

func firstMessageIn(ctx context.Context) *FirstMessage {
	f, _ := ctx.Value(firstMessageKey{}).(*FirstMessage)
	return f
}

func firstMessageOf(typed string, w *WorkerStarted) *FirstMessage {
	if typed == "" && w != nil && w.Kickoff {
		typed = workspace.WorkerTaskText(w.Parent, w.Task)
	}
	return NewFirstMessage(typed)
}

func (f *FirstMessage) brings(o tmuxdesk.StartOptions) string {
	text := strings.Join(o.Args, " ")
	if f != nil {
		text += " " + f.text
	}
	return text
}

func (f *FirstMessage) note() *workspace.StartFirst {
	if f == nil || f.text == "" {
		return nil
	}
	return &workspace.StartFirst{Text: f.text}
}

func (f *FirstMessage) noted(ws *workspace.Workspace, token string) {
	if f.note() == nil {
		return
	}
	if f.ws, f.token = ws, token; f.OnNote != nil {
		f.OnNote()
	}
}

func (f *FirstMessage) Going() error {
	if f == nil || f.token == "" {
		return nil
	}
	if err := f.ws.MarkStartFirst(f.token); err != nil {
		return fmt.Errorf("Arbor could not note that it goes in (%w), so nothing was typed", err)
	}
	return nil
}

func (f *FirstMessage) Settle() {
	if f == nil || f.token == "" || f.stays {
		return
	}
	if f.ws.SettleStartFirst(f.token) != nil && f.book != nil {
		f.book.firstDone(f.token)
	}
}

func (f *FirstMessage) stay() bool {
	if f != nil && f.token != "" {
		_ = f.ws.KeepStartFirst(f.token)
	}
	return f.leave(true)
}

func (f *FirstMessage) leave(untyped bool) bool {
	if f == nil || f.token == "" || f.book == nil {
		return false
	}
	f.stays = true
	f.book.leaveFirst(f.token, untyped)
	return true
}

func (f *FirstMessage) keptID() string {
	id := workspace.NewHeldID()
	if f != nil && len(f.token) >= len(id) {
		return f.token[:len(id)]
	}
	return id
}

func (f *FirstMessage) wentIn() {
	if f != nil && f.older != nil {
		f.older()
	}
	if f != nil && f.told != nil {
		f.told()
	}
}

func (f *FirstMessage) Before(ctx context.Context) context.Context {
	return tmuxdesk.WithBeforePaste(ctx, f.Going)
}

type firstHeldError struct {
	err    error
	byHand bool
	behind string
	unheld string
}

func (e firstHeldError) Error() string {
	if e.behind != "" {
		return e.behind + "; Arbor keeps this one and does not type it by itself: once the other is sent or dropped, r opens it"
	}
	if e.unheld != "" {
		return "Arbor could not hold it (" + e.unheld + "); Arbor keeps it and does not type it by itself: r opens it"
	}
	why, _, _ := strings.Cut(e.err.Error(), "; nothing was typed")
	if e.err == tmuxdesk.ErrNotAgent {
		why = "Arbor does not see the agent in front in its pane"
	}
	if e.byHand {
		return why + ", and " + processUnread + "; Arbor keeps it and does not type it by itself: r opens it"
	}
	return why + "; Arbor keeps it and types it once the agent is at rest with an empty input box"
}

func (e firstHeldError) Unwrap() error { return e.err }

const (
	processUnread = "Arbor can't tell which process runs in its pane"
	noProcess     = "unread"
)

func FirstHeld(err error) bool {
	var held firstHeldError
	return errors.As(err, &held)
}

func (m *State) holdFirst(f *FirstMessage, text string, err error) error {
	if err == nil || f == nil || f.to.Pane == "" || errors.Is(err, tmuxdesk.ErrPasteTried) {
		return err
	}
	if f.lines {
		if f.late == nil {
			return err
		}
		if f.older != nil {
			f.older()
		}
		key := workspace.HeldKey(f.to.Project, f.to.Agent)
		_, _ = m.host.Workspace().ChangeHeldMail(func(all map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
			if m.fromAgent(all[key]) {
				backToMail(all, mail, key)
			}
		})
		f.late()
		return firstHeldError{err: err}
	}
	if m.desk == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(m.agents.Ctx, callTimeout)
	defer cancel()
	process, perr := m.desk.PaneProcess(ctx, f.to.Pane)
	if tmuxdesk.PaneGone(perr) {
		return err
	}
	e, held, behind := f.to, false, ""
	if perr != nil {
		process, e.Stopped = noProcess, processUnread
	}
	e.ID, e.State, e.Process, e.Text, e.At, e.First = f.keptID(), workspace.HeldWaiting, process, tmuxdesk.CleanSendText(text), m.now().UTC(), true
	key := workspace.HeldKey(e.Project, e.Agent)
	_, herr := m.host.Workspace().ChangeHeldMail(func(all map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
		cur, ok := all[key]
		if ok && !backToMail(all, mail, key) && (!cur.First || workspace.SparesFirst(cur.Text, cur.Edited, f.text) || perr == nil && cur.Process == process) {
			behind = waitsAhead(cur)
			return
		}
		all[key], held = e, true
	})
	switch {
	case herr != nil && f.stay():
		return firstHeldError{err: err, byHand: true, unheld: common.CleanLine(herr.Error(), 100)}
	case herr != nil:
		return err
	case held:
		return firstHeldError{err: err, byHand: perr != nil}
	case f.stay():
		return firstHeldError{err: err, byHand: true, behind: behind}
	}
	return errors.New(behind + ", so Arbor did not type this one")
}

func waitsAhead(e workspace.HeldMessage) string {
	switch {
	case e.State == workspace.HeldSending:
		return "another message is being typed into it now"
	case e.State == workspace.HeldInBox:
		return "an earlier message may still be in its input box"
	case e.From != "":
		return "a message from " + common.CleanLine(e.From, common.MaxTitleRunes) + " waits for it already"
	case e.First && !e.Edited:
		return "an earlier first message waits for it already"
	}
	return "a message you wrote waits for it already"
}

func FirstMayBeIn(err error) bool { return errors.Is(err, tmuxdesk.ErrPasteTried) }

func MayBeInSays(what string, err error) string {
	return cantTellIn(what) + " (" + common.ClaudeErrorText(err) + "): look at its pane"
}

func cantTellIn(what string) string { return "Arbor can't tell whether " + what + " went in" }

func firstByHand(err error) bool {
	var held firstHeldError
	return errors.As(err, &held) && held.byHand
}

func (m *State) dropOlderFirst(projects, names []string, text string) {
	ws, now := m.host.Workspace(), m.now()
	older := func(_ string, h workspace.HeldMessage) bool {
		return h.First && !workspace.SparesFirst(h.Text, h.Edited, text) && slices.Contains(projects, h.Project) &&
			(h.State != workspace.HeldSending || heldStale(h.SendingAt, now)) &&
			slices.ContainsFunc(names, func(name string) bool { return workspace.SameAgentName(h.Agent, name) })
	}
	all, _ := ws.LoadHeld()
	for key, h := range all {
		if older(key, h) {
			_, _ = ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { maps.DeleteFunc(all, older) })
			return
		}
	}
}

func (m *State) typeFirst(ctx context.Context, f *FirstMessage, session string) error {
	text := cmp.Or(f.typed, f.text)
	return m.firstEnded(ctx, f, text, m.typeCodexPrompt(f.Before(ctx), session, text))
}

func (m *State) firstEnded(ctx context.Context, f *FirstMessage, text string, err error) error {
	if err != nil && ctx.Err() == context.Canceled {
		f.leave(false)
		return err
	}
	err = m.holdFirst(f, text, err)
	if FirstMayBeIn(err) && f.leave(false) {
		_ = f.ws.UnsureStartFirst(f.token)
	}
	f.Settle()
	if err == nil {
		f.wentIn()
	}
	return err
}

func startFailed(err error) error {
	if _, runs := tmuxdesk.RunsIn(err); runs || tmuxdesk.StartUnsure(err) {
		return err
	}
	return fmt.Errorf("the agent did not start: %w", err)
}

func owedSays(f *workspace.StartFirst) string {
	if f.Going {
		return cantTellIn("its first message")
	}
	return "it started without its first message"
}

func (m *State) owedFirst(row Row) (owed workspace.StartNote, ok bool) {
	for _, n := range m.starts.owed {
		if n.Session == row.TmuxName && n.Project == row.ProjectID && (!ok || n.At.After(owed.At)) {
			owed, ok = n, true
		}
	}
	return owed, ok
}

func (m *State) lastTurnOf(row Row) time.Time {
	at := m.agents.LastAt[row.Key]
	if fig := m.agents.Tokens[row.Key]; fig.Tokens > 0 && fig.LastActive.After(at) {
		at = fig.LastActive
	}
	return at
}

func (m *State) lastTurn(project, agent string) time.Time {
	_, row, _, _, _ := m.heldAgent(workspace.HeldMessage{Project: project, Agent: agent})
	return m.lastTurnOf(row)
}

func firstWorkedOn(n workspace.StartNote, lastTurn func(project, agent string) time.Time) bool {
	return n.Taken && n.First.Going && n.First.Unsure && !workspace.FirstSetAside(n.Token) && lastTurn(n.Project, n.Session).After(n.At)
}

func onlyByHand(e workspace.HeldMessage, now time.Time) bool {
	return e.Stopped != "" || e.State == workspace.HeldInBox || now.Sub(e.At) > heldMaxAge
}

func FirstAheadSays(ws *workspace.Workspace, project, agent, program, text string, now time.Time) string {
	all, _ := ws.LoadHeld()
	held := all[workspace.HeldKey(project, agent)]
	byHand := onlyByHand(held, now)
	switch {
	case held.First && !byHand, ws.OwesFirst(project, agent, text, now):
		return " " + agent + "'s own first message goes in before it."
	case held.First, ws.OwesFirst(project, agent, text, time.Time{}):
		says := " " + agent + "'s own first message waits for the person to send it: this one goes in after that"
		if programs.ByProgram(program).Rule(programs.Usage).Allowed {
			says += ", or once " + agent + " has worked since its start"
		}
		return says + "."
	}
	return ""
}

func (m *State) stepsAside(key string, e workspace.HeldMessage) bool {
	h, now := &m.agents.Answer.Held, m.now()
	last, tried := h.tried[key]
	return e.First && e.From == "" && e.State != workspace.HeldSending && !e.Gone && m.heldDraft(e) && !m.heldOpen(key) &&
		!(tried && now.Sub(last) < heldRetryGap) && m.mailBehind(e) > 0 && m.lastTurn(e.Project, e.Agent).After(e.At)
}

func (m *State) stepAside(key string, e workspace.HeldMessage) tea.Cmd {
	ws, h := m.host.Workspace(), &m.agents.Answer.Held
	h.sending, h.tried[key] = key, m.now()
	n := workspace.StartNote{Token: workspace.AsideToken(e.ID), Project: e.Project, Program: e.Program, Name: e.Agent, Session: e.Agent, At: e.At, Taken: true, First: &workspace.StartFirst{Text: e.Text, Going: e.State == workspace.HeldInBox, Edited: e.Edited}}
	return func() tea.Msg {
		res := heldMsg{kind: heldStopped, key: key, name: e.Shown, agent: e.Agent}
		var kept error
		res.pruned, res.err = ws.ChangeHeld(func(all map[string]workspace.HeldMessage) {
			if cur := all[key]; cur.ID != e.ID || cur.State != e.State || cur.Stopped != e.Stopped || !cur.At.Equal(e.At) || cur.Text != e.Text {
				return
			}
			if kept = ws.PutStartNote(n); kept == nil {
				delete(all, key)
			}
		})
		res.err = cmp.Or(res.err, kept)
		return res
	}
}

func (m *State) owedNote(row Row, f *workspace.StartFirst) string {
	learned := m.roles.conversationOf(row.TmuxName, func(k programs.Kind) bool { return k.Learns(programs.ConversationOwnFolder) })
	switch {
	case learned != "" || m.agents.Tokens[row.Key].Tokens > 0 || m.agents.Last[row.Key] != "":
		return owedSays(f) + ", and its conversation has turns already: read it first"
	case m.heldWorking(row):
		return owedSays(f) + ", and it is working already"
	}
	return owedSays(f)
}

func (m *State) longPromptFile(row Row, f *workspace.StartFirst) bool {
	r, _ := m.roles.get(row.TmuxName)
	role := firstText(m.agents.Started[row.TmuxName].Role, r.Role)
	if role == "" || len(f.Text) <= tmuxdesk.MaxSendBytes {
		return false
	}
	got, problem := m.resolveRoleOn(role, rowKind(row).ID)
	if problem != "" {
		return false
	}
	info, err := os.Stat(got.PromptFile)
	return err == nil && info.Size() > MaxPromptFile
}

func (m *State) saveOwed(e workspace.HeldMessage, n *workspace.StartNote, who answerTarget) tea.Cmd {
	e.ID = n.Token[:len(e.ID)]
	ws := m.host.Workspace()
	if ws == nil {
		return m.saveHeld(e, false, "", who)
	}
	save := m.writeHeld(ws, e, false, "", who)
	return m.trackSave(e, who, func() heldMsg {
		msg := heldMsg{kind: heldSaved, name: e.Shown, agent: e.Agent, program: e.Program, text: e.Text}
		owed, err := ws.StartNotes()
		if msg.err, msg.gone = err, owed[n.Token].First == nil; err == nil && !msg.gone {
			msg = save()
		}
		msg.owed, msg.gone, msg.clash = n.Token, msg.gone || msg.clash, false
		switch {
		case msg.err != nil:
		case !msg.gone:
			_ = ws.DropStartNote(n.Token)
		case e.Text == strings.TrimSpace(n.First.Text):
			msg.text = ""
		}
		return msg
	})
}
