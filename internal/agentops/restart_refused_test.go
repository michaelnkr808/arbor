package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// Regression: :restart over an agent whose launch can't be carried over
// (started by hand with --session-id) said "Restarted 2 agents" and
// never named it. It counts as not restarted, named with the reason, in the
// question and in the last notice.
func TestRestartNamesAnAgentWhoseLaunchCantBeCarriedOver(t *testing.T) {
	r := newFoldRig(t, true)
	for _, name := range []string{"alpha", "handref"} {
		n, err := r.h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "claude:"+name)
		if err != nil {
			t.Fatal(err)
		}
		n.ClaudeID, n.AgentRuntime, n.Outside = name, tree.RuntimeClaude, true
	}
	r.h.restartRows = []RestartRow{restartRow("alpha", 101), restartRow("handref", 102)}
	why := "it was started with --session-id, which Arbor can't pass on (Arbor decides which conversation an agent continues)"
	r.h.launches = map[int]RestartLaunch{101: {Model: "fable"}}
	r.h.launchWhy = map[int]string{102: why}
	r.beginRestart(t)
	if !strings.Contains(r.h.notice, "Restart 1 idle agent?") || !strings.Contains(r.h.notice, "handref ("+why+") is left alone") {
		t.Errorf("question %q", r.h.notice)
	}
	r.press(t, "y")
	want := "Restarted 1 of 2 agents, continuing its own conversation; not restarted: handref (" + why + ")"
	if r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}
