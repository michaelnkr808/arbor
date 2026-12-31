package agentsview

import (
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const mailSettle = 3 * time.Minute

type mailStanding int

const (
	standsUnknown mailStanding = iota
	standsUnread
	standsOther
	standsNot
	standsSame
)

func (m *State) mailStands(project, name string, at time.Time) (mailStanding, tree.Process) {
	for _, p := range m.host.ProjectTrees() {
		if p.ID != project {
			continue
		}
		if p.Tree == nil || p.Held {
			break
		}
		stands := standsNot
		for _, n := range p.Tree.State().Nodes {
			if !tree.RecordHoldsName(n) || n.Process.TmuxSession != name {
				continue
			}
			if tracking.WasIn(n, name, at) {
				return standsSame, n.Process
			}
			stands = standsUnknown
			if n.Process.Since > at.UnixMilli() {
				stands = standsOther
			}
		}
		return stands, tree.Process{}
	}
	return standsUnread, tree.Process{}
}

func (m *State) mailSettled(key string) bool {
	h, now := &m.agents.Answer.Held, m.now()
	if h.unsure == nil {
		h.unsure = map[string]time.Time{}
	}
	first, seen := h.unsure[key]
	if !seen {
		h.unsure[key] = now
	}
	return seen && now.Sub(first) >= mailSettle
}

func mailEnded(name string) string {
	return common.CleanLine(name, common.MaxTitleRunes) + " ended or was deleted before it could be typed in"
}

func MailText(from, text string) string {
	if from == workspace.MailFromArbor {
		return "Message from Arbor, not from an agent: " + text
	}
	return "Message from " + from + ", another agent in this project (sent with arbor send; to answer, run: arbor send " + from + " \"your answer\"): " + text
}

func MailLimit(program string) int { return replyLimit(program, true) }

func MailProblem(from, text, program string) string {
	full := MailText(from, text)
	if n, most := tmuxdesk.MessageSize(program, full), MailLimit(program); n > most {
		return "is too long by " + groupDigits(n-most) + " characters (with the line Arbor puts before it): write it to a file and send its path"
	}
	if why := tmuxdesk.OpenCodeReplyProblem(full); programs.ByProgram(program).IsOpenCode() && why != "" {
		return why
	}
	return ""
}

func mailOf(e workspace.HeldMessage) (workspace.MailMessage, bool) {
	text, ours := strings.CutPrefix(e.Text, MailText(e.From, ""))
	pid := e.PID
	if own, _, found := strings.Cut(e.Process, "/"); found {
		if n, err := strconv.Atoi(own); err == nil {
			pid = n
		}
	}
	return workspace.MailMessage{ID: workspace.NewHeldID(), Project: e.Project, To: e.Agent, From: e.From, Text: text, At: e.At, Pane: e.Pane, PanePID: pid},
		ours && e.From != "" && e.State == workspace.HeldWaiting && pid > 1
}

func backToMail(all map[string]workspace.HeldMessage, mail *[]workspace.MailMessage, key string) bool {
	e, ok := mailOf(all[key])
	if ok {
		*mail = append(*mail, e)
		delete(all, key)
	}
	return ok
}

func mailKey(e workspace.MailMessage) string { return "mail\x00" + e.ID }

func (m *State) mailNext() tea.Cmd {
	a := &m.agents
	h := &a.Answer.Held
	mail := append([]workspace.MailMessage(nil), h.Mail...)
	lines := map[string]bool{}
	for _, e := range mail {
		lines[e.ID] = projectMessage(m.host.Workspace(), e.Project, e.From, e.To, e.Text)
	}
	sort.SliceStable(mail, func(i, j int) bool {
		if a, b := lines[mail[i].ID], lines[mail[j].ID]; a != b {
			return a
		}
		return mail[i].At.Before(mail[j].At)
	})
	now := m.now()
	busy := map[string]bool{}
	for _, e := range mail {
		key := workspace.HeldKey(e.Project, e.To)
		_, behind := h.All[key]
		if busy[key+e.Pane] {
			continue
		}
		busy[key+e.Pane] = true
		if last, ok := h.tried[mailKey(e)]; ok && now.Sub(last) < heldRetryGap {
			continue
		}
		if now.Sub(e.At) > heldMaxAge {
			h.sending, h.tried[mailKey(e)] = key, now
			return m.loseMail(key, e, "it was older than a day")
		}
		if m.heldOpen(key) {
			continue
		}
		t, row, gone, missing, live := m.heldAgent(workspace.HeldMessage{Project: e.Project, Agent: e.To})
		if a.PanesUnread && live && !behind {
			from, to := common.CleanLine(e.From, common.MaxTitleRunes), common.CleanLine(firstText(t.shownName(), e.To), common.MaxTitleRunes)
			why := m.listUnread(t.Program)
			if gone != "" {
				why = "tmux can't list its panes, so Arbor can't tell whether " + to + " is running"
			}
			if why != "" {
				m.tellHeld(mailKey(e), "A message from "+from+" to "+to+" waits: "+why)
			}
		}
		stands, own := m.mailStands(e.Project, e.To, e.At)
		if live && (missing || gone != "") && !a.PanesUnread && stands == standsNot {
			if m.mailSettled(mailKey(e)) {
				h.sending, h.tried[mailKey(e)] = key, now
				return m.loseMail(key, e, mailEnded(e.To))
			}
			continue
		}
		if !live || missing || gone != "" || behind || !workspace.MailProgram(t.Program) {
			delete(h.unsure, mailKey(e))
			continue
		}
		same := (stands == standsSame || stands == standsUnread) && !projectMessage(m.host.Workspace(), e.Project, e.From, e.To, e.Text)
		again := same && own.TmuxPane == t.Pane.PaneID
		if same && !again && t.Pane.PaneID != e.Pane && (stands == standsUnread || !m.mailSettled(mailKey(e))) {
			continue
		}
		if again || t.Pane.PaneID == e.Pane {
			delete(h.unsure, mailKey(e))
		}
		if m.listUnread(t.Program) != "" || m.heldWorking(row) {
			continue
		}
		held := workspace.HeldMessage{
			ID: workspace.NewHeldID(), State: workspace.HeldWaiting,
			Project: e.Project, Agent: e.To, Shown: t.Shown, Program: t.Program,
			Pane: t.Pane.PaneID, PID: t.Pane.PID,
			Text: MailText(e.From, e.Text), At: e.At, From: e.From,
		}
		if row.Session != nil {
			held.Conversation = row.Session.SessionID
		}
		h.sending, h.tried[mailKey(e)] = key, now
		if !again && t.Pane.PaneID != e.Pane {
			return m.dropOldMail(key, e, t)
		}
		if why := MailProblem(e.From, e.Text, t.Program); why != "" {
			return m.fileMail(key, e, "it "+why)
		}
		if !same {
			return m.moveMail(key, e, held, "", false)
		}
		pid := e.PanePID
		if again {
			pid = own.TmuxPID
		}
		return m.carryMail(key, e, held, pid)
	}
	return nil
}

// fileMail takes a message its agent can't take whole out of the mailbox: the
// text goes to a file for the person, and its sender is told.
func (m *State) fileMail(key string, e workspace.MailMessage, why string) tea.Cmd {
	ws, now, tell := m.host.Workspace(), m.now(), m.mailSender(e.Project, e.From, e.To, e.At)
	return func() tea.Msg {
		res := heldMsg{kind: heldMailMoved, key: key, name: e.To, agent: e.To, from: e.From, refused: why}
		if res.filed, res.err = ws.KeepUndelivered(e.ID, e.From, e.To, e.Text, now); res.err != nil {
			return res
		}
		res.pruned, res.err = ws.ChangeHeldMail(func(_ map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
			for i, x := range *mail {
				if x.ID == e.ID {
					*mail = append((*mail)[:i:i], (*mail)[i+1:]...)
					res.sent = true
					return
				}
			}
		})
		if res.sent && res.err == nil {
			res.untold = tell(why, res.filed)
		}
		return res
	}
}

// mailSender returns what tells the agent from, when the run that sent a
// message at the time at still runs, that the agent to did not get it. What it
// returns is said to the person: "" unless the sender could not be told.
func (m *State) mailSender(project, from, to string, at time.Time) func(why, path string) string {
	t, row, gone, missing, live := m.heldAgent(workspace.HeldMessage{Project: project, Agent: from})
	began := row.Since
	if row.Session != nil {
		began = row.Session.Started
	}
	stands, _ := m.mailStands(project, from, at)
	if !live || missing || gone != "" || t.Pane.PaneID == "" || !workspace.MailProgram(t.Program) || stands == standsOther || stands != standsSame && began.After(at) {
		untold := ""
		if stands == standsUnread && began.After(at) {
			untold = " (" + common.CleanLine(from, common.MaxTitleRunes) + " was not told: another Arbor window holds its project, so this one can't tell whether it is the agent that sent it)"
		}
		return func(string, string) string { return untold }
	}
	ws, desk, ctx, now := m.host.Workspace(), m.desk, m.agents.Ctx, m.now()
	return func(why, path string) string {
		text := "your message to " + to + " was not delivered: " + why + "."
		if path != "" {
			text += " Arbor kept its text in " + path + "."
		}
		pid, err := desk.PanePID(ctx, t.Pane.PaneID)
		if err == nil {
			err = ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: from, From: workspace.MailFromArbor,
				Text: text, At: now.UTC(), Pane: t.Pane.PaneID, PanePID: pid})
		}
		if err != nil {
			return " (" + common.CleanLine(from, common.MaxTitleRunes) + " was not told: " + common.CleanLine(err.Error(), 100) + ")"
		}
		return ""
	}
}

func (m *State) dropOldMail(key string, e workspace.MailMessage, t answerTarget) tea.Cmd {
	desk, ctx := m.desk, m.agents.Ctx
	drop := m.loseMail(key, e, mailRestarted(t.shownName()))
	return func() tea.Msg {
		runs := func() (bool, error) { return desk.PaneRuns(ctx, e.Pane, e.PanePID) }
		if startUnlisted(ctx, desk, e.To, e.Pane, t.Pane.PaneID, runs) {
			return heldMsg{kind: heldMailMoved, key: key, name: t.shownName(), agent: e.To, from: e.From}
		}
		return drop()
	}
}

func (m *State) loseMail(key string, e workspace.MailMessage, why string) tea.Cmd {
	if projectMessage(m.host.Workspace(), e.Project, e.From, e.To, e.Text) {
		return m.moveMail(key, e, workspace.HeldMessage{}, why, false)
	}
	return m.fileMail(key, e, why)
}

func (m *State) carryMail(key string, e workspace.MailMessage, held workspace.HeldMessage, own int) tea.Cmd {
	desk, ctx := m.desk, m.agents.Ctx
	moves := func(pid int) tea.Cmd {
		e := e
		e.PanePID = pid
		return m.moveMail(key, e, held, "", true)
	}
	sent, started := moves(e.PanePID), moves(own)
	return func() tea.Msg {
		if held.Pane == e.Pane {
			if holds, _ := desk.PaneHolds(ctx, held.Pane, e.PanePID); holds {
				return sent()
			}
		}
		holds, err := desk.PaneHolds(ctx, held.Pane, own)
		if holds {
			return started()
		}
		if tmuxdesk.PaneGone(err) {
			err = nil
		}
		return heldMsg{kind: heldMailMoved, key: key, name: held.Shown, agent: e.To, from: e.From, err: err}
	}
}

func mailRestarted(name string) string {
	return common.CleanLine(name, common.MaxTitleRunes) + " was restarted since it was sent"
}

func (m *State) moveMail(key string, e workspace.MailMessage, held workspace.HeldMessage, drop string, same bool) tea.Cmd {
	ws, desk, ctx, now := m.host.Workspace(), m.desk, m.agents.Ctx, m.now()
	turn := m.lastTurn(e.Project, e.To)
	lose := func() tea.Msg { return nil }
	if held.ID != "" {
		lose = m.loseMail(key, e, mailRestarted(firstText(held.Shown, e.To)))
	}
	return func() tea.Msg {
		res := heldMsg{kind: heldMailMoved, key: key, name: firstText(held.Shown, e.To), agent: e.To, from: e.From}
		if held.ID != "" {
			holds, err := desk.PaneHolds(ctx, held.Pane, e.PanePID)
			if same && (tmuxdesk.PaneGone(err) || err == nil && !holds) {
				return res
			}
			if err != nil {
				res.err = err
				return res
			}
			if !holds {
				return lose()
			}
		}
		res.refused = drop
		if held.ID != "" && heldByProcess(held.Program) {
			p, err := desk.PaneProcess(ctx, held.Pane)
			if err != nil {
				res.err = err
				return res
			}
			held.Process = p
		}
		if held.ID != "" && ws.OwesFirst(e.Project, e.To, e.Text, turn) {
			return res
		}
		if res.err = ws.SettleFirstKeptAs(e.ID); res.err != nil {
			return res
		}
		moved := false
		res.pruned, res.err = ws.ChangeHeldMail(func(all map[string]workspace.HeldMessage, mail *[]workspace.MailMessage) {
			if _, ok := all[key]; ok && held.ID != "" {
				return
			}
			for i, x := range *mail {
				if x.ID != e.ID {
					continue
				}
				*mail = append((*mail)[:i:i], (*mail)[i+1:]...)
				if held.ID != "" {
					all[key] = held
				} else if projectMessage(ws, e.Project, e.From, e.To, e.Text) {
					missedTelling(ws, e.Project, e.To, now)
				}
				moved = true
				return
			}
		})
		res.sent = moved
		return res
	}
}

func (m *State) handleMailMoved(msg heldMsg) tea.Cmd {
	m.agents.Answer.Held.sending = ""
	name := common.CleanLine(firstText(msg.name, msg.agent), common.MaxTitleRunes)
	from := common.CleanLine(msg.from, common.MaxTitleRunes)
	switch {
	case msg.err != nil:
		m.host.SetNotice("Could not take the message from " + from + " for " + name + ": " + common.CleanLine(msg.err.Error(), 100))
		return nil
	case !msg.sent:
	case msg.refused != "":
		note := "The message from " + from + " to " + name + " was not delivered: " + msg.refused + msg.untold
		if msg.filed != "" {
			note += ". Its text is in " + msg.filed
		}
		m.host.SetNotice(note)
		m.logAnswer(msg.agent, "dropped a message from "+from+" to "+name+": "+msg.refused)
	default:
		m.host.SetNotice("A message from " + from + " to " + name + " is held for it: it is sent when " + name + " is at rest")
		m.logAnswer(msg.agent, "held a message from "+from+" for "+name)
	}
	return m.heldTick()
}
