package tracking

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAStartingRowKeyStaysOnlyForTheSameStart(t *testing.T) {
	mk := func(session, pane string, p Proc) *tree.Node {
		n := &tree.Node{ID: "1.1", Type: tree.NodeAgent, ResumeID: "c1", ClaudeID: "tmux:" + session, LiveKey: "tmux:" + session}
		WriteProcess(n, Written{Pane: Pane{Server: "srv", Session: session, ID: pane, First: p}})
		return n
	}
	now := Proc{200, "S200"}
	o := mk("x", "%2", now)
	for _, c := range []struct {
		what string
		f    *tree.Node
		key  string
		want bool
	}{
		{"the same start", mk("x", "%2", now), "tmux:x", true},
		{"another process", mk("x", "%2", Proc{300, "S300"}), "tmux:x", false},
		{"the same pid with another start time", mk("x", "%2", Proc{200, "S201"}), "tmux:x", false},
		{"another pane", mk("x", "%3", now), "tmux:x", false},
		{"another session", mk("x-2", "%2", now), "tmux:x", false},
		{"a row key that is a listing's", mk("x", "%2", now), "claude:L1", false},
		{"a row key of another name", mk("x", "%2", now), "tmux:y", false},
	} {
		o.LiveKey = c.key
		c.f.ClaudeID, c.f.LiveKey = "L2", ""
		if got := StartingKeyStays(o, c.f); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}
