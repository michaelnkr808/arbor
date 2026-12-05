package agentops

import (
	"testing"
)

// A record Arbor writes when it starts an agent again carries the new
// process's identity (its start time and tmux server, read right after the
// start: Host.Identifier), so the tracking rule can bind it from the
// first poll on (docs/reference/agent-tracking.md, "Records are whole when written").
func TestARestoreWritesTheProcessIdentity(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	h.running = map[int]string{8888: "S-restored"}
	h.server = "srv2"
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if n.Process.TmuxPID != 8888 || n.Process.AgentPID != 8888 || n.Process.AgentStart != "S-restored" || n.Process.PaneStart != "S-restored" || n.Process.ProcServer != "srv2" || n.Process.ProcAt == 0 || n.Process.ProcUnknown {
		t.Errorf("the restored record: %+v", n)
	}
	if n.Process.ClaudeStart != "S-restored" {
		t.Errorf("the record's start is not the new process's: %q", n.Process.ClaudeStart)
	}
}
