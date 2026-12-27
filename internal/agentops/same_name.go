package agentops

import (
	"slices"
	"strconv"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func listedProcess(e AgentEntry) int {
	switch {
	case e.ListedPanePID > 1:
		return e.ListedPanePID
	case e.ShownConvPID > 1:
		return e.ShownConvPID
	}
	return e.StartedPID
}

func listsOther(n *tree.Node, e AgentEntry) bool {
	if tracking.BindsByProcess(n) {
		return false
	}
	pid, held := listedProcess(e), n.Process.TmuxPID
	if n.Type != tree.NodeAgent || n.Outside || pid <= 1 || held <= 1 || pid == held || held == e.Below.First.PID {
		return false
	}
	return n.ResumeID == "" || e.RunsConv != n.ResumeID && !programs.ByRuntime(n.AgentRuntime).Resumes(e.ListedPaneArgv, n.ResumeID)
}

func (m *State) takeProofs(project string, listed []AgentEntry, polledAt time.Time) (entries []AgentEntry, proven map[string]bool) {
	entries, proven = slices.Clone(listed), map[string]bool{}
	for i := range entries {
		e := &entries[i]
		p := e.Proven
		if e.StartedHere || p.Pane.First.PID <= 1 || !m.nameLeft(project, e.Key, p.Pane.First.PID, polledAt) {
			continue
		}
		proven[e.Key] = true
		e.StartedHere, e.StartedPane, e.StartedPID, e.StartedStart = true, p.Pane.ID, p.Pane.First.PID, p.Pane.First.Start
		e.StartedModel, e.StartedEffort, e.StartedSkip, e.StartedDir = p.Model, p.Effort, p.Skip, p.Dir
		e.StartedReport = tmuxdesk.Report{Name: p.Report}
	}
	return entries, proven
}

func (m *State) nameLeft(project, key string, pid int, polledAt time.Time) bool {
	left := false
	for _, n := range m.agentNodes() {
		if n.Type != tree.NodeAgent || !n.Kept || agentKey(n) != key {
			continue
		}
		if n.Paused || n.StoppedByRestart || n.Process.TmuxPID == pid || writtenAfter(n, polledAt) || m.book().stopping[n.ID] || m.startClaimed(n, project) {
			return false
		}
		left = left || n.Process.TmuxPID > 1
	}
	return left
}

func recordsNothing(n *tree.Node) bool {
	return !n.Kept && !n.Outside && n.Process.TmuxSession == ""
}

func writtenAfter(n *tree.Node, polledAt time.Time) bool {
	return n.Process.ProcAt > 0 && !polledAt.IsZero() && time.UnixMilli(n.Process.ProcAt).After(polledAt)
}

func (m *State) nameTaken(project string, n *tree.Node, r tracking.SyncRecord, e AgentEntry) bool {
	switch {
	case !listsOther(n, e):
		return false
	case !r.Facts.Live:
		return r.Ended
	}
	return e.StartedHere && e.StartedPID == listedProcess(e) && !r.WrittenAfterPoll && !m.book().stopping[n.ID] && !m.startClaimed(n, project)
}

func (m *State) countMiss(nameTaken map[string]bool) func(id string) int {
	return func(id string) int {
		if n := m.host.Tree().Get(id); n != nil && nameTaken[id] {
			if gone, known := m.host.ProcessGone(n.Process.TmuxPID, n.Process.ClaudeStart); known && gone {
				return m.host.MissesToRemove()
			}
		}
		return m.host.AddMiss(id)
	}
}

func (m *State) followsEnded(n *tree.Node) string {
	if tracking.BindsByProcess(n) {
		return ""
	}
	if !tracking.LiveClaim(n) || n.Process.TmuxPID <= 1 {
		return ""
	}
	if gone, known := m.host.ProcessGone(n.Process.TmuxPID, n.Process.ClaudeStart); !known || !gone {
		return ""
	}
	for _, e := range m.host.ProjectAgents() {
		if e.Key == agentKey(n) && listsOther(n, e) {
			return "Arbor's record of " + common.Quoted(agentName(n)) + " is of an earlier start under that name, whose process (" + strconv.Itoa(n.Process.TmuxPID) +
				") has ended, and Arbor can't prove it started the one running there now (" + strconv.Itoa(listedProcess(e)) +
				"), so it can't tell which conversation that one is in: quit it in its own pane, then start it again from Arbor"
		}
	}
	return ""
}

func (m *State) belowShellWhy(n *tree.Node) string {
	if n == nil || n.Outside || !tracking.LiveClaim(n) {
		return ""
	}
	for _, e := range m.host.ProjectAgents() {
		if e.Key != agentKey(n) || e.Below.ID == "" {
			continue
		}
		gone, known := m.host.ProcessGone(n.Process.TmuxPID, n.Process.ClaudeStart)
		resumed := n.ResumeID != "" && e.RunsConv == n.ResumeID && (gone || !known)
		if resumed || n.Process.TmuxPID > 1 && n.Process.TmuxPID == e.Below.First.PID {
			return "it was resumed by hand below a shell in its tmux pane, and Arbor starts an agent again only in a pane of its own: quit it in its own pane, then start it again from Arbor"
		}
	}
	return ""
}

func (m *State) refusedBelowShell(n *tree.Node) bool {
	why := m.belowShellWhy(n)
	if why != "" {
		m.host.SetNotice("Not paused: " + common.CleanLine(agentName(n), common.MaxTitleRunes) + ": " + why)
	}
	return why != ""
}

func (m *State) BelowShellWhy(key string) string {
	r, ok := m.restartRowWith(key)
	if !ok || r.NodeRow || r.Worker {
		return ""
	}
	return m.belowShellWhy(m.nodeOfRow(r))
}
