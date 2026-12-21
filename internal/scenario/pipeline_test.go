package scenario

import (
	"strings"
	"testing"
)

// :pipeline draws the project's agents: two agents started with c, each on
// its own arbor/ branch with no pull request, both have a box with a dashed
// "no PR" chip; Esc goes back to the list.
func TestPipelineShowsTwoAgentsAtWork(t *testing.T) {
	d, pane := open(t)
	var branches, names []string
	for range 2 {
		name := startAgent(d, pane)
		names = append(names, name)
		a, _, ok := agentIn(d, name)
		if !ok {
			t.Fatalf("no stand-in runs for %s", name)
		}
		branches = append(branches, strings.TrimSpace(d.Git(a.Cwd, "rev-parse", "--abbrev-ref", "HEAD")))
	}
	for _, b := range branches {
		if !strings.HasPrefix(b, "arbor/") {
			t.Fatalf("an agent is on %q, not an arbor/ branch", b)
		}
	}
	d.Keys(pane, ":")
	d.Type(pane, "pipeline")
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "both agents on the diagram with their work", func(s string) bool {
		return (strings.Contains(s, "◇ you") || strings.Contains(s, "◆ you")) && strings.Contains(s, names[0]) && strings.Contains(s, names[1]) && strings.Count(s, "no PR") >= 2
	})
	d.Press(pane, "Escape", "the list again", func(s string) bool {
		return onList(s) && !strings.Contains(s, "no PR")
	})
}
