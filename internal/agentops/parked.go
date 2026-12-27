package agentops

import (
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

type BackgroundKnower interface {
	BackgroundOnly(n *tree.Node) string
}

func (m *State) backgroundOnly(n *tree.Node) string {
	b, ok := m.host.(BackgroundKnower)
	if !ok || n == nil || n.Outside {
		return ""
	}
	return b.BackgroundOnly(n)
}

func (m *State) keepsInBackground(n *tree.Node) bool {
	if m.backgroundOnly(n) == "" {
		return false
	}
	m.notGone(n)
	if !restartCandidate(n) {
		return false
	}
	n.Paused, n.StoppedByRestart = true, false
	m.notePaused(n)
	_ = m.host.Tree().SetClaudeState(n.ID, "paused", tree.StatusIdle)
	m.host.ForgetMiss(n.ID)
	m.host.LogEvent("Agent " + common.Quoted(agentName(n)) + ": its terminal is gone, but its conversation still runs in the background of Claude Code")
	return true
}

func (m *State) refusedInBackground(n *tree.Node) bool {
	why := m.backgroundOnly(n)
	if why == "" || !n.Paused && !n.StoppedByRestart {
		return false
	}
	m.refuse(Outcome{Kind: NotBack, Name: common.CleanLine(agentName(n), common.MaxTitleRunes), Reason: why})
	return true
}
