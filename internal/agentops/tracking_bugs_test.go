package agentops

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// The case "record without a start time" of docs/reference/agent-tracking.md: a restore wrote the
// record of the new process without its start time (only a later listing
// filled it). An agent restored with w that never got listed (it sat on a
// startup question), then lost to a second tmux restart whose new processes
// reused its pid, was ended instead of offered by R again: with no start
// time, the reused pid looked like the agent still running. A record knows
// its process's start time from the moment Arbor writes it.
func TestARestoredAgentKnowsItsStartAcrossASecondRestart(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	if !n.StoppedByRestart {
		t.Fatalf("not stopped by the first restart: %+v", n)
	}
	h.running = map[int]string{8888: "S-restored"} // the restored process, as ps reads it right after the start
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if n.StoppedByRestart || n.Process.TmuxPID != 8888 {
		t.Fatalf("after w: %+v notice %q", n, h.notice)
	}
	if n.Process.ClaudeStart == "" {
		t.Errorf("the restored record was written without its process's start time: %+v", n)
	}
	// Never listed; the tmux server goes again, and pid 8888 now belongs to
	// another process.
	h.server = "a second server"
	h.running = map[int]string{8888: "S-other"}
	syncTimes(st, 4)
	if !n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Errorf("the restored agent was not kept for R after the second restart: %+v", n)
	}
}
