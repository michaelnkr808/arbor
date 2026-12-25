package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestTheRecordKeepsWhereTheModelCameFrom(t *testing.T) {
	n := &tree.Node{Type: tree.NodeAgent}
	if !recordStartedWith(n, AgentEntry{StartedRole: "Lit", StartedFrom: tree.ModelDefault}) || n.ModelFrom != tree.ModelDefault {
		t.Fatalf("not recorded: %+v", n)
	}
	if recordStartedWith(n, AgentEntry{StartedRole: "Lit"}) || n.ModelFrom != tree.ModelDefault {
		t.Errorf("a start again that says nothing dropped it: %+v", n)
	}
	if !recordStartedWith(n, AgentEntry{StartedRole: "Lit", StartedModel: "opus", StartedFrom: tree.ModelOfIdentity}) || n.ModelFrom != tree.ModelOfIdentity || n.AgentModel != "opus" {
		t.Errorf("a start on the identity's model: %+v", n)
	}
	if recordStartedWith(&tree.Node{Type: tree.NodeAgent}, AgentEntry{}) {
		t.Error("a start with nothing to say changed the record")
	}
}

func TestAModelSwitchedInsideTheProgramIsThePersonsChoice(t *testing.T) {
	for _, k := range programs.All() {
		before, after := "claude-sonnet-4-5", "claude-opus-4-5"
		if !k.IsClaudeCode() {
			before, after = "make/one", "make/two"
		}
		for _, started := range []bool{true, false} {
			for _, c := range []struct{ model, from string }{
				{before, tree.ModelOfIdentity}, {before, tree.ModelPicked}, {"", tree.ModelUnnamed}, {"", tree.ModelDefault},
			} {
				n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: k.Runtime, AgentRole: "Lit", AgentModel: c.model, ModelFrom: c.from}
				n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
				e := AgentEntry{StartedRole: "Lit", StartedModel: c.model, StartedFrom: c.from}
				poll := func(live string) {
					e.LiveModel, e.LiveModelAt = live, startedAt.Add(time.Minute)
					if started {
						recordStartedWith(n, e)
					}
					followModel(n, e)
				}
				poll(before)
				if n.AgentModel != c.model || n.ModelFrom != c.from {
					t.Errorf("%s from %q: no switch, recorded %q from %q", k.Name, c.from, n.AgentModel, n.ModelFrom)
				}
				poll(after)
				poll(after)
				if n.AgentModel != after || n.ModelFrom != tree.ModelPicked {
					t.Errorf("%s from %q (start known %v): switched, recorded %q from %q", k.Name, c.from, started, n.AgentModel, n.ModelFrom)
				}
				tracking.WriteProcess(n, tracking.Written{At: startedAt.Add(time.Hour)})
				if n.ModelSeen != "" || n.AgentModel != after {
					t.Errorf("%s: a new process keeps what the last one ran: %+v", k.Name, n)
				}
			}
		}
	}
}
