package agentops

import (
	"context"
	"errors"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type endedThen int

const (
	endedStartAgain endedThen = iota + 1
	endedForget
)

type endedStop struct {
	Session string
	Pane    string
	PID     int
	Then    endedThen
}

func EndedRecord(nodes map[string]*tree.Node, session string) *tree.Node {
	if session == "" {
		return nil
	}
	var hit *tree.Node
	for _, n := range nodes {
		p := n.Process
		if n.Type != tree.NodeAgent || n.Outside || n.Paused || n.StoppedByRestart || n.EndedByYou || n.Status == tree.StatusFolded ||
			!tracking.BindsByProcess(n) || !programs.ByRuntime(n.AgentRuntime).IsClaudeCode() ||
			p.TmuxSession != session || p.TmuxPane == "" || p.TmuxPID <= 0 {
			continue
		}
		if hit != nil {
			return nil
		}
		hit = n
	}
	return hit
}

func (m *State) StartEndedAgain(id string) tea.Cmd {
	if m.fold != nil {
		m.host.SetNotice(m.paneRefusal())
		return nil
	}
	n := m.host.Tree().Get(id)
	if why := m.endedAgainRefusal(n); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	return m.closeEndedPane(n, endedStartAgain)
}

func (m *State) StartEndedGone(id string) tea.Cmd {
	if m.fold != nil {
		m.host.SetNotice(m.paneRefusal())
		return nil
	}
	n := m.host.Tree().Get(id)
	if why := m.endedAgainRefusal(n); why != "" {
		m.host.SetNotice(why)
		return nil
	}
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + ": its pane had already closed; starting it again")
	delete(m.book().seenAlive, n.ID)
	delete(m.book().seenServer, n.ID)
	return m.reviveAndRestore(n)
}

func (m *State) reviveAndRestore(n *tree.Node) tea.Cmd {
	if n.Status == tree.StatusKilled {
		_ = m.host.Tree().ReviveAgent(n.ID)
	}
	n.StoppedByRestart, n.EndUnseen = true, false
	_ = m.host.Tree().SetClaudeState(n.ID, "", tree.StatusIdle)
	m.host.ForgetMiss(n.ID)
	m.host.Persist()
	return m.restoreOne(n)
}

func (m *State) endedAgainRefusal(n *tree.Node) string {
	if n == nil || EndedRecord(map[string]*tree.Node{n.ID: n}, n.Process.TmuxSession) != n {
		return "Arbor has no record of starting that agent, so R did nothing; its pane is left as it is"
	}
	if m.book().restoring[n.ID] {
		return agentName(n) + " is being started again right now"
	}
	if why := m.host.RestoreRefusal(); why != "" {
		return why
	}
	if _, why := m.restoreItemFor(n); why != "" {
		return "Not started again: " + common.CleanLine(why, 160) + "; its pane is left as it is"
	}
	return ""
}

type endedPaneCloser interface {
	StopEndedAgentPane(ctx context.Context, session, pane string, pid int) (string, error)
}

func (m *State) closeEndedPane(n *tree.Node, then endedThen) tea.Cmd {
	host, project, id := m.host, m.host.Project().ID, n.ID
	closer, ok := host.(endedPaneCloser)
	if !ok {
		key := "R"
		if then == endedForget {
			key = "d"
		}
		host.SetNotice("Arbor can't close " + agentName(n) + "'s ended pane from here, so " + key + " did nothing; its pane is left as it is")
		return nil
	}
	stop := &endedStop{Session: n.Process.TmuxSession, Pane: n.Process.TmuxPane, PID: n.Process.TmuxPID, Then: then}
	host.SetNotice("Closing " + agentName(n) + "'s ended pane...")
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		out := deleteDoneMsg{NodeID: id, Project: project, Kind: deleteStarted, Ended: stop}
		out.Stop, out.Err = closer.StopEndedAgentPane(ctx, stop.Session, stop.Pane, stop.PID)
		return out
	}
}

func (m *State) handleEndedStop(msg deleteDoneMsg) tea.Cmd {
	n := m.host.Tree().Get(msg.NodeID)
	if n == nil {
		if msg.Ended.Then == endedForget {
			m.endedSettled(msg.Project, msg.NodeID, "its record is gone")
		}
		return nil
	}
	if msg.Ended.Then == endedForget {
		why := m.handleEndedForget(n, msg)
		m.endedSettled(msg.Project, n.ID, why)
		return nil
	}
	name, s := agentName(n), msg.Ended
	if msg.Err != nil {
		m.host.SetNotice("Not started again: " + name + ": " + common.CleanLine(msg.Err.Error(), 240))
		m.host.LogEvent("Agent " + common.Quoted(name) + ": its ended pane was not closed (" + common.CleanLine(msg.Err.Error(), 100) + ")")
		return nil
	}
	if stopResultOf(msg.Stop) != stopClosed {
		m.host.SetNotice("Not started again: " + name + "'s ended pane " + common.CleanLine(msg.Stop, 120) + ", so Arbor started nothing")
		return nil
	}
	if p := n.Process; p.TmuxSession != s.Session || p.TmuxPane != s.Pane || p.TmuxPID != s.PID || m.endedAgainRefusal(n) != "" {
		m.host.SetNotice("Closed " + name + "'s ended pane, but its record changed meanwhile, so it was not started again")
		return nil
	}
	m.host.LogEvent("Agent " + common.Quoted(name) + ": its ended pane " + s.Pane + " " + msg.Stop + "; starting it again")
	return m.reviveAndRestore(n)
}

type endedRowForgetter interface {
	EndedRowForgotten(session string)
}

func (m *State) BeginDeleteEnded(id string, gone bool) tea.Cmd {
	if m.fold != nil {
		m.host.SetNotice(m.paneRefusal())
		return nil
	}
	d, why := m.planDeleteEnded(m.host.Tree().Get(id), gone)
	if why != "" {
		m.host.SetNotice(why)
		return nil
	}
	m.host.SetNotice("")
	m.stopNode, m.stopName, m.agentDel, m.stopProject = d.NodeID, d.Name, &d, m.host.Project().ID
	return nil
}

func (m *State) planDeleteEnded(n *tree.Node, gone bool) (agentDelete, string) {
	if n == nil || EndedRecord(m.host.Tree().State().Nodes, n.Process.TmuxSession) != n {
		return agentDelete{}, "Arbor has no record of starting that agent, so d did nothing; its pane is left as it is"
	}
	if m.book().restoring[n.ID] {
		return agentDelete{}, agentName(n) + " is being started again right now"
	}
	d := agentDelete{NodeID: n.ID, Name: agentName(n), Kind: deleteEnded, Session: n.Process.TmuxSession, Pane: n.Process.TmuxPane, PID: n.Process.TmuxPID}
	if gone {
		d.Kind = deleteEndedGone
	}
	return d, ""
}

func (m *State) endedDeleteKey(msg tea.KeyMsg, d agentDelete) tea.Cmd {
	if msg.String() != "y" {
		m.host.SetNotice("Not deleted")
		return nil
	}
	cmd, why := m.endedDeleteRun(d)
	if why != "" {
		m.host.SetNotice("Not deleted: " + why)
	}
	return cmd
}

func (m *State) endedDeleteRun(d agentDelete) (tea.Cmd, string) {
	n := m.host.Tree().Get(d.NodeID)
	now, why := m.planDeleteEnded(n, d.Kind == deleteEndedGone)
	if why == "" && now != d {
		why = "that agent changed while Arbor asked; nothing was touched"
	}
	if why != "" {
		return nil, common.CleanLine(why, 160)
	}
	if d.Kind == deleteEndedGone {
		m.forgetEnded(n, " The shell you opened in its session was left as it is.")
		return nil, ""
	}
	return m.closeEndedPane(n, endedForget), ""
}

func (m *State) handleEndedForget(n *tree.Node, msg deleteDoneMsg) string {
	name, s := agentName(n), msg.Ended
	if p := n.Process; p.TmuxSession != s.Session || p.TmuxPane != s.Pane || p.TmuxPID != s.PID || EndedRecord(m.host.Tree().State().Nodes, s.Session) != n {
		if msg.Err == nil && stopResultOf(msg.Stop) == stopClosed {
			m.host.SetNotice("Closed " + name + "'s ended pane, but its record changed meanwhile, so it was not deleted")
			return "its ended pane was closed, but its record changed meanwhile"
		}
		m.host.SetNotice("Not deleted: " + name + "'s record changed meanwhile")
		return "its record changed meanwhile"
	}
	var extra string
	switch {
	case msg.Err != nil && !errors.Is(msg.Err, tmuxdesk.ErrNotStartedHere):
		m.host.SetNotice("Not deleted: " + name + ": " + common.CleanLine(msg.Err.Error(), 160) + "; nothing else was touched")
		m.host.LogEvent("Agent " + common.Quoted(name) + ": delete refused (" + common.CleanLine(msg.Err.Error(), 100) + ")")
		return common.CleanLine(msg.Err.Error(), 160)
	case msg.Err != nil:
		why := strings.TrimPrefix(msg.Err.Error(), tmuxdesk.ErrNotStartedHere.Error()+": ")
		extra = " Its ended pane was not closed: " + common.CleanLine(why, 240)
		m.host.LogEvent("Agent " + common.Quoted(name) + ": its ended pane " + s.Pane + " was not closed (" + common.CleanLine(why, 100) + ")")
	case stopResultOf(msg.Stop) == stopClosed:
		extra = " Its ended pane was closed."
	default:
		extra = " Its pane " + common.CleanLine(msg.Stop, 120) + "."
	}
	m.forgetEnded(n, extra)
	return ""
}

func (m *State) forgetEnded(n *tree.Node, extra string) {
	if f, ok := m.host.(endedRowForgetter); ok {
		f.EndedRowForgotten(n.Process.TmuxSession)
	}
	m.finishDelete(n, extra)
}

type EndedPick struct {
	NodeID string
	Name   string
	Gone   bool
	Check  func() string
}

type endedAsk struct {
	project, name string
	picks         []EndedPick
	plans         []agentDelete
	skipped       []string
}

type endedRun struct {
	project, name string
	asked, total  int
	removed       int
	left          []string
	waiting       map[string]string
}

func (m *State) BeginDeleteEndedAll(projectName string, picks []EndedPick) tea.Cmd {
	if m.fold != nil {
		m.host.SetNotice(m.paneRefusal())
		return nil
	}
	if m.QuestionOpen() {
		m.host.SetNotice("Another question is open; answer it first, then d on the heading again")
		return nil
	}
	if r := m.endedRun; r != nil {
		m.host.SetNotice("Removing the ended agents of " + r.name + " is still under way; d on the heading again once it is done")
		return nil
	}
	a := &endedAsk{project: m.host.Project().ID, name: projectName}
	for _, p := range picks {
		why := ""
		if p.Check != nil {
			why = p.Check()
		}
		var d agentDelete
		if why == "" {
			d, why = m.planDeleteEnded(m.host.Tree().Get(p.NodeID), p.Gone)
		}
		if why != "" {
			a.skipped = append(a.skipped, p.Name+" ("+common.CleanLine(why, 120)+")")
			continue
		}
		a.picks, a.plans = append(a.picks, p), append(a.plans, d)
	}
	if len(a.picks) == 0 {
		m.host.SetNotice(common.CleanLine("None of the ended agents under "+projectName+" can be removed now: "+strings.Join(a.skipped, "; "), 300))
		return nil
	}
	m.host.SetNotice("")
	m.endedAsk = a
	return nil
}

func (m *State) endedAllPrompt() string {
	a := m.endedAsk
	q := "Remove " + common.Plural(len(a.picks), "ended agent") + " under " + a.name + "? Each is forgotten as d on its row does, its ended pane closed if still open; worktrees and branches are kept."
	if len(a.skipped) > 0 {
		q += " Left as they are: " + strings.Join(a.skipped, "; ") + "."
	}
	return q + " y/n"
}

func (m *State) endedAllKey(msg tea.KeyMsg) tea.Cmd {
	a := m.endedAsk
	m.endedAsk = nil
	if msg.String() != "y" {
		m.host.SetNotice("Nothing was removed")
		return nil
	}
	r := &endedRun{project: a.project, name: a.name, asked: len(a.picks), total: len(a.picks) + len(a.skipped), left: append([]string(nil), a.skipped...), waiting: map[string]string{}}
	var cmds []tea.Cmd
	for i, p := range a.picks {
		why := ""
		if p.Check != nil {
			why = p.Check()
		}
		var cmd tea.Cmd
		if why == "" {
			cmd, why = m.endedDeleteRun(a.plans[i])
		}
		switch {
		case why != "":
			r.left = append(r.left, p.Name+" ("+why+")")
		case cmd != nil:
			r.waiting[p.NodeID] = p.Name
			cmds = append(cmds, cmd)
		default:
			r.removed++
		}
	}
	if len(r.waiting) == 0 {
		m.endedRunDone(r)
		return nil
	}
	m.endedRun = r
	m.host.SetNotice(r.progress())
	return tea.Batch(cmds...)
}

func (m *State) endedSettled(project, id, why string) {
	r := m.endedRun
	if r == nil || r.project != project {
		return
	}
	name, ok := r.waiting[id]
	if !ok {
		return
	}
	delete(r.waiting, id)
	if why == "" {
		r.removed++
	} else {
		r.left = append(r.left, name+" ("+why+")")
	}
	if len(r.waiting) > 0 {
		m.host.SetNotice(r.progress())
		return
	}
	m.endedRun = nil
	m.endedRunDone(r)
}

func (m *State) endedRunDone(r *endedRun) {
	m.host.SetNotice(common.CleanLine(r.summary(), 300))
	if len(r.left) > 0 {
		m.host.LogEvent(common.CleanLine(r.summary(), 4000))
	}
}

func (r *endedRun) progress() string {
	return "Removing " + common.Plural(r.asked, "ended agent") + " under " + r.name + ": " + strconv.Itoa(r.asked-len(r.waiting)) + " done..."
}

func (r *endedRun) summary() string {
	s := "Removed " + strconv.Itoa(r.removed) + " of " + common.Plural(r.total, "ended agent") + " under " + r.name
	if r.removed == r.total {
		s = "Removed " + common.Plural(r.total, "ended agent") + " under " + r.name
	}
	if len(r.left) > 0 {
		s += "; left: " + strings.Join(r.left, "; ")
	}
	return s
}
