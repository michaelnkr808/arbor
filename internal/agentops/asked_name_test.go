package agentops

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// The name a start was asked to take is written on the agent's record once,
// from this window's start record, and a later start again (which knows no
// asked name, or another) never changes it.
func TestTheAskedNameIsWrittenOnceOnTheRecord(t *testing.T) {
	n := &tree.Node{Type: tree.NodeAgent}
	if !recordStartedWith(n, AgentEntry{StartedAsked: "arb-97"}) || n.AskedName != "arb-97" {
		t.Fatalf("asked name = %q", n.AskedName)
	}
	recordStartedWith(n, AgentEntry{})
	recordStartedWith(n, AgentEntry{StartedAsked: "arb"})
	if n.AskedName != "arb-97" {
		t.Errorf("a start again changed the asked name to %q", n.AskedName)
	}
}

// An agent Arbor takes over gets the tmux session it ran in as its asked
// name, once: the owner's name, which a later clash suffix of Arbor's start
// may be dropped from again. A record that has one keeps it.
func TestAnAdoptedAgentIsAskedAsTheSessionItRanIn(t *testing.T) {
	n := &tree.Node{Type: tree.NodeAgent}
	adoptedAsked(n, "exp")
	adoptedAsked(n, "exp-2")
	if n.AskedName != "exp" {
		t.Errorf("asked name = %q, want exp", n.AskedName)
	}
	none := &tree.Node{Type: tree.NodeAgent}
	adoptedAsked(none, "")
	if none.AskedName != "" {
		t.Errorf("asked name from no session = %q", none.AskedName)
	}
}
