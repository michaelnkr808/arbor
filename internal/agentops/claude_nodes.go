package agentops

import (
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// This file is the words used for an agent node's state. Keeping the node in
// step with the agent, and the keys on an agent node, are in agents.go.

// StartTimeout limits how long starting an agent may take.
const StartTimeout = 90 * time.Second

// ---- words ----

// claudeStatus is the tree status that goes with a session state. None of
// them is final: a finished session can be attached to and continued.
func claudeStatus(state claudecode.State) tree.NodeStatus {
	switch state {
	case claudecode.StateWorking:
		return tree.StatusRunning
	case claudecode.StateNeedsYou:
		return tree.StatusWaiting
	case claudecode.StateIdle, claudecode.StateDone, claudecode.StateFailed, claudecode.StateStopped, claudecode.StateUnknown:
		// idle, done, failed, stopped and unknown all show as an idle node
	}
	return tree.StatusIdle
}

// ---- words for the log ----

// claudeEvent names the change from one state to another when it deserves a
// log line, or returns "". An empty prev means the node was just made.
func claudeEvent(prev, next string) string {
	needs, working := string(claudecode.StateNeedsYou), string(claudecode.StateWorking)
	switch {
	case prev == next || prev == "":
		return ""
	case next == needs:
		return "needs you"
	case prev == working && next == string(claudecode.StateIdle):
		return "went idle"
	case prev == working && next == string(claudecode.StateDone):
		return "finished"
	case next == string(claudecode.StateStopped):
		return "stopped"
	}
	return ""
}

// StartFailureFor words a failed start of an agent (a tmux agent starts
// detached, so a trust prompt is answered by jumping in, not read from the
// error).
func StartFailureFor(what string, err error) string {
	text := common.ClaudeErrorText(err)
	return "Could not start the " + what + ": " + text
}
