package agentsview

import (
	"errors"
	"io/fs"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

const maxDropsPerTick = 20

const mailSweepEvery = 10 * time.Minute

const startShownWithin = time.Minute

type mailDropTaken struct {
	agent string
	drop  workspace.MailDrop
	err   error
}

type mailDropsMsg struct {
	taken   []mailDropTaken
	waiting map[string][]string
}

type mailDropPosted struct {
	from, to, id string
	kept         bool
	err          error
	filed, why   string
	untold       string
}

type mailDropsPosted []mailDropPosted

func (m *State) unreadProjects() map[string]bool {
	unread := map[string]bool{}
	for _, p := range m.host.ProjectTrees() {
		unread[p.ID] = p.Tree == nil || p.Held
	}
	return unread
}

func (m *State) codexSenders() map[string]bool {
	names, unread := map[string]bool{}, m.unreadProjects()
	for _, r := range m.agentRowsWith(false) {
		if r.Head || r.Remote != nil || r.TmuxName == "" || unread[r.ProjectID] || !programs.ByRuntime(r.Runtime).IsCodex() {
			continue
		}
		names[r.TmuxName] = true
	}
	return names
}

func (m *State) mailDropTick() tea.Cmd {
	ws := m.host.Workspace()
	h := &m.agents.Answer.Held
	if ws == nil || h.dropping {
		return nil
	}
	senders := m.codexSenders()
	now := m.now()
	sweep := !m.agents.PanesUnread && now.Sub(h.swept) >= mailSweepEvery
	if len(senders) == 0 && !sweep {
		return nil
	}
	var keep map[string]bool
	if sweep {
		h.swept, keep = now, map[string]bool{}
		for _, r := range m.agentRowsWith(false) {
			if r.TmuxName != "" {
				keep[r.TmuxName] = true
			}
		}
	}
	h.dropping = true
	return func() tea.Msg {
		if keep != nil {
			_ = ws.DropStaleMail(keep)
		}
		var res mailDropsMsg
		all, full := ws.FullMailboxes()
		if all {
			return res
		}
		files, waiting, err := ws.MailDrops(senders, full, maxDropsPerTick)
		res.waiting = waiting
		if err != nil && len(files) == 0 {
			res.taken = append(res.taken, mailDropTaken{err: err})
		}
		for _, f := range files {
			d, err := workspace.TakeMailDrop(f.Path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			res.taken = append(res.taken, mailDropTaken{agent: f.Agent, drop: d, err: err})
		}
		return res
	}
}

func (m *State) handleMailDrops(msg mailDropsMsg) tea.Cmd {
	h := &m.agents.Answer.Held
	h.dropping = false
	for from, tos := range msg.waiting {
		for _, to := range tos {
			key := "dropfull\x00" + from + "\x00" + to
			if h.told == nil {
				h.told = map[string]string{}
			}
			if h.told[key] == "" {
				h.told[key] = "full"
				f, t := common.CleanLine(from, common.MaxTitleRunes), common.CleanLine(to, common.MaxTitleRunes)
				m.host.SetNotice("Messages from " + f + " to " + t + " wait in " + f + "'s mail folder: " + t + "'s mailbox is full")
			}
		}
	}
	var order []string
	var filed []tea.Cmd
	byTarget, unread := map[string][]mailDropTaken{}, m.unreadProjects()
	for _, t := range msg.taken {
		from := common.CleanLine(t.agent, common.MaxTitleRunes)
		if t.err != nil {
			if t.agent == "" {
				m.host.SetNotice("Could not read the agents' mail folders: " + common.CleanLine(t.err.Error(), 100))
			} else {
				m.host.SetNotice("A message left by " + from + " was not sent: " + common.CleanLine(t.err.Error(), 100))
			}
			continue
		}
		if _, _, _, unlisted, _ := m.heldAgent(workspace.HeldMessage{Project: t.drop.Project, Agent: t.agent}); unread[t.drop.Project] && !unlisted {
			filed = append(filed, m.keepMailDrop(t, "Arbor can't read its project right now (another window may be changing it)"))
			continue
		}
		if why := m.mailDropProblem(t.agent, t.drop); why != "" && (m.startsUnseen(t.drop) || m.dropWaits(t.drop)) {
			filed = append(filed, m.keepMailDrop(t, why))
			continue
		} else if why != "" {
			m.host.SetNotice("A message from " + from + " was not sent: " + why)
			m.logAnswer(t.agent, "dropped a message from "+from+": "+why)
			filed = append(filed, m.fileMailDrop(t, why))
			continue
		}
		if _, ok := byTarget[t.drop.To]; !ok {
			order = append(order, t.drop.To)
		}
		byTarget[t.drop.To] = append(byTarget[t.drop.To], t)
	}
	cmds := filed
	for _, to := range order {
		cmds = append(cmds, m.postMailDrops(byTarget[to]))
	}
	return tea.Batch(cmds...)
}

func (m *State) startsUnseen(d workspace.MailDrop) bool {
	st, ok := m.agents.Started[d.To]
	since := m.now().Sub(st.At)
	if !ok || st.ProjectID != d.Project || st.Pane == "" || since < 0 || since > startShownWithin {
		return false
	}
	return m.targetAway(d)
}

func (m *State) targetAway(d workspace.MailDrop) bool {
	_, _, gone, missing, _ := m.heldAgent(workspace.HeldMessage{Project: d.Project, Agent: d.To})
	return missing || gone != ""
}

func (m *State) dropAwaits(d workspace.MailDrop) (rec *tree.Node, paused bool) {
	for _, p := range m.host.ProjectTrees() {
		if p.ID != d.Project || p.Tree == nil || p.Held || !m.targetAway(d) {
			continue
		}
		for _, n := range p.Tree.State().Nodes {
			if !tree.RecordHoldsName(n) || n.Process.TmuxSession != d.To {
				continue
			}
			rec = n
			if (n.Paused || n.StoppedByRestart) && n.Process.TmuxPane != "" && n.Process.TmuxPID > 0 {
				return n, true
			}
		}
	}
	return rec, false
}

func (m *State) dropWaits(d workspace.MailDrop) bool {
	key := "drop\x00" + d.ID
	stands, _ := m.mailStands(d.Project, d.To, d.At)
	if stands == standsSame && m.targetAway(d) && m.now().Sub(d.At) <= heldMaxAge && !m.mailSettled(key) {
		return true
	}
	delete(m.agents.Answer.Held.unsure, key)
	return false
}

func (m *State) keepMailDrop(t mailDropTaken, why string) tea.Cmd {
	ws := m.host.Workspace()
	return func() tea.Msg {
		kept := workspace.WriteMailDrop(tmuxdesk.MailDir(ws.MailDropRoot(), t.agent), t.drop) == nil
		return mailDropsPosted{{from: t.agent, to: t.drop.To, id: t.drop.ID, kept: kept, err: errors.New(why)}}
	}
}

// fileMailDrop keeps the text of a dropped message for the person, and tells
// its sender.
func (m *State) fileMailDrop(t mailDropTaken, why string) tea.Cmd {
	ws, now, tell := m.host.Workspace(), m.now(), m.mailSender(t.drop.Project, t.agent, t.drop.To, t.drop.At)
	return func() tea.Msg {
		p := mailDropPosted{from: t.agent, to: t.drop.To, why: why}
		p.filed, p.err = ws.KeepUndelivered(workspace.NewHeldID(), t.agent, t.drop.To, t.drop.Text, now)
		p.untold = tell(why, p.filed)
		return mailDropsPosted{p}
	}
}

func (m *State) mailDropProblem(from string, d workspace.MailDrop) string {
	to := common.CleanLine(d.To, common.MaxTitleRunes)
	sender := false
	for _, r := range m.agentRowsWith(false) {
		if !r.Head && r.Remote == nil && r.TmuxName == from && r.ProjectID == d.Project && programs.ByRuntime(r.Runtime).IsCodex() {
			sender = true
			break
		}
	}
	switch {
	case !sender:
		return from + " is not a Codex agent Arbor lists in that project"
	case d.To == from:
		return "it was addressed to its own sender"
	}
	t, _, gone, missing, live := m.heldAgent(workspace.HeldMessage{Project: d.Project, Agent: d.To})
	rec, paused := m.dropAwaits(d)
	switch {
	case paused:
		t.Program = programs.ByRuntime(rec.AgentRuntime).Program
	case missing && rec != nil:
		return firstText(m.listUnread(programs.ByRuntime(rec.AgentRuntime).Program), to+" is not running now")
	case missing:
		return to + " is not listed in that project"
	case gone != "":
		return gone
	case !live || t.Pane.PaneID == "":
		return to + " can't be reached now"
	case !workspace.MailProgram(t.Program):
		return to + " runs a program arbor send does not reach"
	}
	if why := MailProblem(from, d.Text, t.Program); why != "" {
		return "the message " + why
	}
	if now := m.now(); now.Sub(d.At) > heldMaxAge {
		return "it was older than a day"
	}
	return ""
}

func (m *State) postMailDrops(list []mailDropTaken) tea.Cmd {
	t, _, _, _, _ := m.heldAgent(workspace.HeldMessage{Project: list[0].drop.Project, Agent: list[0].drop.To})
	ws, desk, ctx, now := m.host.Workspace(), m.desk, m.agents.Ctx, m.now()
	pane, own := t.Pane.PaneID, 0
	if n, paused := m.dropAwaits(list[0].drop); paused {
		pane, own = n.Process.TmuxPane, n.Process.TmuxPID
	}
	return func() tea.Msg {
		var out mailDropsPosted
		var failed error
		for _, x := range list {
			d := x.drop
			res := mailDropPosted{from: x.agent, to: d.To, id: d.ID}
			err := failed
			if err == nil {
				pid := own
				if own == 0 {
					pid, err = desk.PanePID(ctx, pane)
				}
				if err == nil {
					at := d.At.UTC()
					if at.After(now) {
						at = now.UTC()
					}
					err = ws.PostMail(workspace.MailMessage{ID: workspace.NewHeldID(), Project: d.Project, To: d.To, From: x.agent, Text: d.Text, At: at, Pane: pane, PanePID: pid})
				}
			}
			if err != nil {
				failed = err
				res.err = err
				res.kept = workspace.WriteMailDrop(tmuxdesk.MailDir(ws.MailDropRoot(), x.agent), d) == nil
			}
			out = append(out, res)
		}
		return out
	}
}

func (m *State) handleMailDropsPosted(msg mailDropsPosted) tea.Cmd {
	var tick tea.Cmd
	for _, p := range msg {
		if c := m.handleMailDropPosted(p); c != nil {
			tick = c
		}
	}
	return tick
}

func (m *State) handleMailDropPosted(msg mailDropPosted) tea.Cmd {
	if msg.filed != "" && msg.err == nil {
		m.host.SetNotice("A message from " + common.CleanLine(msg.from, common.MaxTitleRunes) + " was not sent: " + msg.why + msg.untold + ". Its text is in " + msg.filed)
		return nil
	}
	h := &m.agents.Answer.Held
	key := "drop\x00" + msg.id
	if msg.err == nil {
		delete(h.told, key)
		delete(h.told, "dropfull\x00"+msg.from+"\x00"+msg.to)
		return m.heldTick()
	}
	from, to := common.CleanLine(msg.from, common.MaxTitleRunes), common.CleanLine(msg.to, common.MaxTitleRunes)
	why := common.CleanLine(msg.err.Error(), 100)
	if !msg.kept {
		delete(h.told, key)
		m.host.SetNotice("The message from " + from + " to " + to + " was lost: " + why + msg.untold)
		m.logAnswer(msg.from, "lost a message from "+from+" to "+to+": "+why)
		return nil
	}
	if h.told == nil {
		h.told = map[string]string{}
	}
	if h.told[key] != why {
		h.told[key] = why
		m.host.SetNotice("The message from " + from + " to " + to + " is kept and tried again: " + why)
	}
	return nil
}
