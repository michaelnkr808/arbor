package agentsview

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
)

// The branch confirm and the c picker's where question put the verb and the
// y/n (or the key that answers) on the first line of the bar at 80 columns.
func TestBranchAndWhereQuestionsPutTheVerbFirstAt80Columns(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.ask(t)
	// The branch question has no y/n any more: its header, in the right pane,
	// says in full what Enter does, verb first.
	h := r.s.agents.Prompt.Header
	if !strings.HasPrefix(h, "Branch ") || !strings.Contains(h, "Enter starts, Esc cancels") {
		t.Errorf("branch header: %q", h)
	}
	r.s.agents.Prompt = Prompt{} // put the question away
	var first, rest string

	w := newBranchRig(t, tree.RuntimeClaude)
	if out, err := exec.Command("git", "-C", w.alpha.Path, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Skipf("git init: %v %s", err, out)
	}
	plan := &wherePlan{Choice: AgentChoice{Kind: ChoicePlain}, Name: "agent1", Base: "main"}
	w.s.handleWhereReady(whereReadyMsg{Plan: plan, Err: errors.New("detached HEAD")})
	first, rest = ui.SplitPrompt(w.s.agents.Prompt.Question, 80)
	if !strings.HasPrefix(first, "Start ") || !strings.Contains(first, "f yes") || !strings.Contains(first+rest, "Esc cancels") {
		t.Errorf("where question: %q | %q", first, rest)
	}
}
