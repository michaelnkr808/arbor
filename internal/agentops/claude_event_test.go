package agentops

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/claudecode"
)

func TestTheLogWordsForAClaudeAgentsStateChanges(t *testing.T) {
	s := func(st claudecode.State) string { return string(st) }
	for _, c := range []struct {
		name       string
		prev, next claudecode.State
		want       string
	}{
		{"working to idle", claudecode.StateWorking, claudecode.StateIdle, "went idle"},
		{"working to done", claudecode.StateWorking, claudecode.StateDone, "finished"},
		{"idle to needs you", claudecode.StateIdle, claudecode.StateNeedsYou, "needs you"},
		{"working to stopped", claudecode.StateWorking, claudecode.StateStopped, "stopped"},
		{"idle to working", claudecode.StateIdle, claudecode.StateWorking, ""},
		{"idle to done", claudecode.StateIdle, claudecode.StateDone, ""},
	} {
		if got := claudeEvent(s(c.prev), s(c.next)); got != c.want {
			t.Errorf("%s: log word = %q, want %q", c.name, got, c.want)
		}
	}
	if got := claudeEvent("", s(claudecode.StateIdle)); got != "" {
		t.Errorf("a node just made: log word = %q, want none", got)
	}
}
