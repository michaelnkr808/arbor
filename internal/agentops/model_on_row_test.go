package agentops

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestASwitchToAnotherVersionOrTheDefaultIsRecordedBeforeAnAnswer(t *testing.T) {
	for _, c := range []struct{ had, said, want, from string }{
		{"claude-opus-5-5", "Opus 5.6", "opus", tree.ModelPicked},
		{"claude-opus-5-6", "Opus 5.6", "claude-opus-5-6", tree.ModelPicked},
		{"claude-opus-5-6[1m]", "Opus 5.6 (1M context)", "claude-opus-5-6[1m]", tree.ModelPicked},
		{"claude-opus-5-5[1m]", "Opus 5.6 (1M context)", "opus", tree.ModelPicked},
		{"opus", "Opus 5.6", "opus", tree.ModelPicked},
		{"claude-fable-5-2", "Default (recommended)", "", tree.ModelDefault},
	} {
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: tree.RuntimeClaude, AgentModel: c.had, ModelFrom: tree.ModelOfIdentity}
		n.Process.TmuxSession, n.Process.ProcAt = "lit", startedAt.UnixMilli()
		followModel(n, AgentEntry{TellsSwitch: true, SwitchedTo: c.said, SwitchedAt: startedAt.Add(time.Minute)})
		if n.AgentModel != c.want || n.ModelFrom != c.from {
			t.Errorf("on %q, set to %q: recorded %q from %q", c.had, c.said, n.AgentModel, n.ModelFrom)
		}
	}
}

func TestAnOpenCodePickWaitsOnTheRecordAndThenIsTheModel(t *testing.T) {
	k := programs.ByID(programs.IDOpenCode)
	for _, had := range []struct{ model, from string }{{"opencode/big-pickle", tree.ModelOfIdentity}, {"", tree.ModelUnnamed}} {
		n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: k.Runtime, AgentModel: had.model, ModelFrom: had.from}
		n.Process.TmuxSession, n.Process.TmuxPID, n.Process.ProcAt = "lit", 70, startedAt.UnixMilli()
		followModel(n, AgentEntry{ShownUnsent: true, ShownModel: "Small Onion OpenCode", ShownPID: 71})
		if n.ModelShown != "" {
			t.Errorf("another process's screen: %q", n.ModelShown)
		}
		followModel(n, AgentEntry{ShownUnsent: true, ShownModel: "Small Onion OpenCode", ShownPID: 70})
		if n.ModelShown != "Small Onion OpenCode" || n.ModelSeen != "" || n.AgentModel != had.model {
			t.Errorf("the pick: %+v", n)
		}
		followModel(n, AgentEntry{ShownUnsent: true, ShownPID: 70, LiveModel: "opencode/small-onion", LiveModelAt: startedAt.Add(time.Minute)})
		if n.ModelShown != "" || n.AgentModel != "opencode/small-onion" || n.ModelFrom != tree.ModelPicked {
			t.Errorf("on %q, once sent: shown %q, recorded %q from %q", had.model, n.ModelShown, n.AgentModel, n.ModelFrom)
		}
	}
}
