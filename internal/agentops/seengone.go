package agentops

import (
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func (m *State) noteGone(n *tree.Node) bool {
	b := m.book()
	server, known := m.host.TmuxServer()
	if !known || server == "" || !b.seenAlive[n.ID] || b.seenServer[n.ID] != server || n.Process.ProcServer != server || !restartCandidate(n) || !m.recordGone(n) {
		return false
	}
	if m.allWent(n, server) && b.goneOnce[n.ID] != server {
		if b.goneOnce == nil {
			b.goneOnce = map[string]string{}
		}
		b.goneOnce[n.ID] = server
		return false
	}
	tracking.NoteGone(n)
	return true
}

func (m *State) notGone(n *tree.Node) bool {
	delete(m.book().goneOnce, n.ID)
	return tracking.ForgetGone(n)
}

func (m *State) endUnseen(n *tree.Node) bool {
	b := m.book()
	return !b.seenAlive[n.ID] || b.goneOnce[n.ID] != "" && b.goneOnce[n.ID] == n.Process.ProcServer
}

func (m *State) recordGone(n *tree.Node) bool {
	pid, start := n.Process.TmuxPID, n.Process.ClaudeStart
	if tracking.BindsByProcess(n) && n.Process.AgentPID > 1 {
		pid, start = n.Process.AgentPID, n.Process.AgentStart
	}
	gone, known := m.host.ProcessGone(pid, start)
	return known && gone
}

func (m *State) allWent(n *tree.Node, server string) bool {
	for _, e := range m.host.ProjectEngines() {
		for _, o := range e.agentNodes() {
			if o == n || o.Process.ProcServer != server || !restartCandidate(o) {
				continue
			}
			if !e.recordGone(o) {
				return false
			}
		}
	}
	return true
}
