package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// Arbor passes --name on every start of a Claude Code agent, so the Arbor name
// is the agent's name from its first minute. A fresh c start used to leave it
// out (only a fork and a start again had it).

// A fresh start in the project folder (c, then f in a repo; the only way
// outside one) is named after its tmux session.
func TestAFreshStartInTheProjectFolderIsNamedAfterItsSession(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	r.run(t, r.s.startAgent(AgentChoice{Kind: ChoicePlain}, "agent1"))
	if len(r.opts) != 1 || !r.opts[0].NameAsSession {
		t.Fatalf("start options %+v, want NameAsSession", r.opts)
	}
}

// A lead and an approved specialist start through the same options as a plain
// agent (AgentOptions), so the name goes with them too.
func TestTheOptionsOfEveryClaudeStartCarryTheName(t *testing.T) {
	r := newBranchRig(t, tree.RuntimeClaude)
	opts, problem := r.s.AgentOptions(AgentChoice{Kind: ChoicePlain}, "lit")
	if problem != "" || !opts.NameAsSession {
		t.Fatalf("plain: %+v (%q)", opts, problem)
	}
}
