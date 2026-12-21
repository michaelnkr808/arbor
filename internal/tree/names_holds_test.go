package tree

import "testing"

func TestWhichRecordsHoldTheirName(t *testing.T) {
	agent := func(status NodeStatus, session string, endedByYou bool) *Node {
		n := &Node{Type: NodeAgent, Status: status, EndedByYou: endedByYou}
		n.Process.TmuxSession = session
		return n
	}
	running := agent(StatusIdle, "arb", false)
	paused := agent(StatusIdle, "arb", false)
	paused.Paused = true
	stopped := agent(StatusIdle, "arb", false)
	stopped.StoppedByRestart = true
	for _, c := range []struct {
		name string
		n    *Node
		want bool
	}{
		{"idle", running, true},
		{"paused", paused, true},
		{"stopped by a restart", stopped, true},
		{"running", agent(StatusRunning, "arb", false), true},
		{"ended by the owner", agent(StatusIdle, "arb", true), false},
		{"killed", agent(StatusKilled, "arb", false), false},
		{"folded", agent(StatusFolded, "arb", false), false},
		{"no tmux name", agent(StatusIdle, "", false), false},
		{"not an agent", &Node{Type: NodeReview, Process: Process{TmuxSession: "arb"}}, false},
		{"no record", nil, false},
	} {
		if got := RecordHoldsName(c.n); got != c.want {
			t.Errorf("%s: holds its name = %v, want %v", c.name, got, c.want)
		}
	}
}
