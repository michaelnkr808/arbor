package agentops

import (
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// RowConversation is the record of the listed agent with this row key, of a
// program that does not list its conversations (Codex), and the conversation
// a later start of it would continue (conversationToEnd: the one its agent
// reported, or the one learned in a worktree of its own, checked against the
// program's own files), or why Arbor does not know it. :close
// (internal/app/close.go) reads it before its question and again at y, and
// never guesses a conversation.
func (m *State) RowConversation(key string) (n *tree.Node, id, why string) {
	r, ok := m.restartRowWith(key)
	if !ok {
		return nil, "", "that agent is not on the list any more"
	}
	n = m.nodeOfRow(m.CurrentProcess(r))
	if n == nil || n.Outside {
		return nil, "", "Arbor has no record of this " + programs.ByRuntime(r.Runtime).Name + " agent in " + common.CleanLine(m.host.Project().Name, 30)
	}
	if why := m.belowShellWhy(n); why != "" {
		return n, "", why
	}
	id, why = m.conversationToEnd(n)
	return n, id, why
}

func (m *State) RecordConversation(n *tree.Node) string {
	if n == nil || n.Outside {
		return ""
	}
	id, _ := m.conversationOf(n)
	return id
}

// RowConversationKnown is the conversation the record of the listed agent
// with this row key holds now (conversationOf), "" when it holds none: a
// cheap look, with no check against the program's own files.
func (m *State) RowConversationKnown(key string) string {
	r, ok := m.restartRowWith(key)
	if !ok {
		return ""
	}
	n := m.nodeOfRow(m.CurrentProcess(r))
	if n == nil || n.Outside {
		return ""
	}
	id, _ := m.conversationOf(n)
	return id
}
