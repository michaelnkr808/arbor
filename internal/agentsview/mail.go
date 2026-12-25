package agentsview

import (
	"sort"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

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

func mailKey(e workspace.MailMessage) string { return "mail\x00" + e.ID }

func (m *State) mailNext() tea.Cmd {
	a := &m.agents
	h := &a.Answer.Held
	mail := append([]workspace.MailMessage(nil), h.Mail...)
	sort.SliceStable(mail, func(i, j int) bool { return mail[i].At.Before(mail[j].At) })
	now := m.now()
	busy := map[string]bool{}
	for _, e := range mail {
		key := workspace.HeldKey(e.Project, e.To)
		if _, held := h.All[key]; held || busy[key+e.Pane] {
			continue
		}
		busy[key+e.Pane] = true
		if last, ok := h.tried[mailKey(e)]; ok && now.Sub(last) < heldRetryGap {
			continue
		}
		if now.Sub(e.At) > heldMaxAge {
			h.sending, h.tried[mailKey(e)] = key, now
			return m.moveMail(key, e, workspace.HeldMessage{}, "it was older than a day")
		}
		if box := a.Answer.Reply; box.Open && box.Hold != holdNone && workspace.HeldKey(box.HoldProject, box.Who.Name) == key {
			continue
		}
		t, row, gone, missing, live := m.heldAgent(workspace.HeldMessage{Project: e.Project, Agent: e.To})
		if a.PanesUnread && live {
			from, to := common.CleanLine(e.From, common.MaxTitleRunes), common.CleanLine(firstText(t.shownName(), e.To), common.MaxTitleRunes)
			why := m.listUnread(t.Program)
			if gone != "" {
				why = "tmux can't list its panes, so Arbor can't tell whether " + to + " is running"
			}
			if why != "" {
				m.tellHeld(mailKey(e), "A message from "+from+" to "+to+" waits: "+why)
			}
		}
		if !live || missing || gone != "" || !workspace.MailProgram(t.Program) {
			continue
		}
		if m.listUnread(t.Program) != "" || m.heldWorking(row) {
			continue
		}
		held := workspace.HeldMessage{
			ID: workspace.NewHeldID(), State: workspace.HeldWaiting,
			Project: e.Project, Agent: e.To, Shown: t.Shown, Program: t.Program,
			Pane: t.Pane.PaneID, PID: t.Pane.PID,
			Text: MailText(e.From, e.Text), At: now.UTC(), From: e.From,
		}
		if row.Session != nil {
			held.Conversation = row.Session.SessionID
		}
		h.sending, h.tried[mailKey(e)] = key, now
		if t.Pane.PaneID != e.Pane {
			return m.dropOldMail(key, e, t)
		}
		if why := MailProblem(e.From, e.Text, t.Program); why != "" {
			return m.fileMail(key, e, "it "+why)
		}
		return m.moveMail(key, e, held, "")
	}
	return nil
}

// fileMail takes a message its agent can't take whole out of the mailbox: the
// text goes to a file for the person, and its sender is told.
func (m *State) fileMail(key string, e workspace.MailMessage, why string) tea.Cmd {
	ws, now, tell := m.host.Workspace(), m.now(), m.mailSender(e.Project, e.From, e.To)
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
			tell(why, res.filed)
		}
		return res
	}
}

// mailSender returns what tells the agent from, when it still runs, that its
// message to the agent to was not delivered.
func (m *State) mailSender(project, from, to string) func(why, path string) {
	t, _, gone, missing, live := m.heldAgent(workspace.HeldMessage{Project: project, Agent: from})
	if !live || missing || gone != "" || t.Pane.PaneID == "" || !workspace.MailProgram(t.Program) {
		return func(string, string) {}
	}
	ws, desk, ctx, now := m.host.Workspace(), m.desk, m.agents.Ctx, m.now()
	return func(why, path string) {
		pid, err := desk.PanePID(ctx, t.Pane.PaneID)
		if err != nil {
			return
		}
		_ = ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: project, To: from, From: workspace.MailFromArbor,
			Text: "your message to " + to + " was not delivered: " + why + ". Arbor kept its text in " + path + ".", At: now.UTC(), Pane: t.Pane.PaneID, PanePID: pid})
	}
}

func (m *State) dropOldMail(key string, e workspace.MailMessage, t answerTarget) tea.Cmd {
	desk, ctx := m.desk, m.agents.Ctx
	drop := m.moveMail(key, e, workspace.HeldMessage{}, mailRestarted(t.shownName()))
	return func() tea.Msg {
		runs := func() (bool, error) { return desk.PaneRuns(ctx, e.Pane, e.PanePID) }
		if startUnlisted(ctx, desk, e.To, e.Pane, t.Pane.PaneID, runs) {
			return heldMsg{kind: heldMailMoved, key: key, name: t.shownName(), agent: e.To, from: e.From}
		}
		return drop()
	}
}

func mailRestarted(name string) string {
	return common.CleanLine(name, common.MaxTitleRunes) + " was restarted since it was sent"
}

func (m *State) moveMail(key string, e workspace.MailMessage, held workspace.HeldMessage, drop string) tea.Cmd {
	ws, desk, ctx, now := m.host.Workspace(), m.desk, m.agents.Ctx, m.now()
	return func() tea.Msg {
		res := heldMsg{kind: heldMailMoved, key: key, name: firstText(held.Shown, e.To), agent: e.To, from: e.From}
		if held.ID != "" {
			pid, err := desk.PanePID(ctx, held.Pane)
			if err != nil {
				res.err = err
				return res
			}
			if pid != e.PanePID {
				held, drop = workspace.HeldMessage{}, mailRestarted(res.name)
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
		note := "The message from " + from + " to " + name + " was not delivered: " + msg.refused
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
