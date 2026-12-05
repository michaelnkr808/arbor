package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// An agent started by hand with words of their own
// ("CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 claude --chrome ..."): :restart starts
// it again with them as its extra flags, and its record keeps them, so the
// next :close, w, :restart or R gives them again.
func TestARestartedHandAgentKeepsTheOwnersWords(t *testing.T) {
	r := newFoldRig(t, true)
	adopted, err := r.h.tree.AddAgentNode(tree.RootID, "alpha", tree.NodeAgent, "claude:alpha")
	if err != nil {
		t.Fatal(err)
	}
	adopted.ClaudeID, adopted.AgentRuntime, adopted.Outside = "alpha", tree.RuntimeClaude, true
	adopted.Process.ClaudePID, adopted.Process.ClaudeStart = 101, "start-alpha"
	r.h.restartRows = []RestartRow{restartRow("alpha", 101)}
	words := []string{"CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0", "--chrome"}
	r.h.launches = map[int]RestartLaunch{101: {Args: []string{"--name", "my-agent"}, Flags: words}}
	r.beginRestart(t)
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "Restarted 1 agent") {
		t.Fatalf("notice %q", r.h.notice)
	}
	if len(r.h.keeps) != 1 {
		t.Fatalf("started again %d times", len(r.h.keeps))
	}
	const text = "CLAUDE_CODE_EXPERIMENTAL_CODE_MODE=0 --chrome"
	if len(r.h.notedSpecs) != 1 || r.h.notedSpecs[0].Flags != text {
		t.Errorf("the record of the start = %+v, want flags %q", r.h.notedSpecs, text)
	}
	if n := r.h.tree.Get(adopted.ID); n == nil || n.Outside || n.AgentFlags != text {
		t.Errorf("node = %+v, want Arbor's own with flags %q", n, text)
	}
}
