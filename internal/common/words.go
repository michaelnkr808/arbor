package common

import (
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// NodeStateWords says what a node is doing, in plain words. A status this
// function doesn't know is shown by its own name instead of being guessed.
func NodeStateWords(n *tree.Node) string {
	if n.Type.IsAgent() {
		return ClaudeNodeWords(n) // the agent's own state: working, needs you, idle...
	}
	switch n.Status {
	case tree.StatusIdle:
		return "idle"
	case tree.StatusRunning:
		return "running"
	case tree.StatusWaiting:
		return "needs you"
	case tree.StatusCompleted:
		return "finished"
	case tree.StatusFolded:
		return "folded"
	case tree.StatusKilled:
		return "killed"
	}
	return string(n.Status)
}

// ClaudeNodeWords says what an agent node is doing: its agent's last seen
// state, or "ended" once the agent is gone.
func ClaudeNodeWords(n *tree.Node) string {
	if n.Status == tree.StatusKilled {
		return "ended"
	}
	if n.Paused {
		return "paused"
	}
	return ClaudeStateWords(n.ClaudeState)
}

// ClaudeStateWords says a Claude session state in plain words.
func ClaudeStateWords(state string) string {
	switch state {
	case "":
		return "starting"
	case string(claudecode.StateNeedsYou):
		return "needs you"
	case string(claudecode.StateWorking), string(claudecode.StateIdle), string(claudecode.StateDone),
		string(claudecode.StateFailed), string(claudecode.StateStopped):
		return state
	}
	return "unknown"
}

// SessionName is what a session is called on screen. Claude's own name for
// a session is free text, so it is cleaned (one line, capped) before it can
// reach a notification or a row.
func SessionName(s claudecode.Session) string {
	if s.Name != "" {
		return CleanLine(s.Name, MaxTitleRunes)
	}
	return "terminal session " + s.ID
}

// ClaudeErrorText is a failure from claude as one clean line.
func ClaudeErrorText(err error) string {
	return CleanLine(err.Error(), 160)
}
