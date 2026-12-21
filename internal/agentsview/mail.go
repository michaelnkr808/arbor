package agentsview

import (
	"sort"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func MailText(from, text string) string {
	return "Message from " + from + ", another agent in this project (sent with arbor send; to answer, run: arbor send " + from + " \"your answer\"): " + text
}

func MailLimit(program string) int { return replyLimit(program, true) }

func MailProblem(from, text, program string) string {
	full := MailText(from, text)
	if n, most := utf8.RuneCountInString(full), MailLimit(program); n > most {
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
		if _, held := h.All[key]; held || busy[key] {
			continue
		}
		busy[key] = true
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
		if !live || missing || gone != "" || !workspace.MailProgram(t.Program) {
			continue
		}
		if a.ClaudeUnknown && programs.ByProgram(t.Program).IsClaudeCode() || m.heldWorking(row) {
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
			return m.moveMail(key, e, workspace.HeldMessage{}, mailRestarted(t.shownName()))
		}
		return m.moveMail(key, e, held, "")
	}
	return nil
}

func mailRestarted(name string) string {
	return common.CleanLine(name, common.MaxTitleRunes) + " was restarted since it was sent"
}

func (m *State) moveMail(key string, e workspace.MailMessage, held workspace.HeldMessage, drop string) tea.Cmd {
	ws, desk, ctx := m.host.Workspace(), m.desk, m.agents.Ctx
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
		m.host.SetNotice("The message from " + from + " to " + name + " was not delivered: " + msg.refused)
		m.logAnswer(msg.agent, "dropped a message from "+from+" to "+name+": "+msg.refused)
	default:
		m.host.SetNotice("A message from " + from + " to " + name + " is held for it: it is sent when " + name + " is at rest")
		m.logAnswer(msg.agent, "held a message from "+from+" for "+name)
	}
	return m.heldTick()
}
