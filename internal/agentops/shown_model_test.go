package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestTheModelOnTheScreenIsKeptOfTheAgentsOwnProcessOnly(t *testing.T) {
	n := &tree.Node{Type: tree.NodeAgent, AgentRuntime: "grok", AgentModel: "grok-4.7", ModelFrom: tree.ModelOfIdentity}
	n.Process.TmuxPID = 70
	shown := func(name string, pid int) bool { return followModel(n, AgentEntry{ShownModel: name, ShownPID: pid}) }
	if shown("Grok 4.7", 71) || n.ModelShown != "" {
		t.Errorf("another process's screen: %+v", n)
	}
	if !shown("Grok 4.7", 70) || shown("Grok 4.7", 70) || !shown("Grok 5", 70) || n.ModelSeen != "Grok 4.7" || n.ModelShown != "Grok 5" {
		t.Errorf("seen %q, shown %q", n.ModelSeen, n.ModelShown)
	}
	if n.AgentModel != "grok-4.7" || n.ModelFrom != tree.ModelOfIdentity {
		t.Errorf("the record changed before the list was asked: %q from %q", n.AgentModel, n.ModelFrom)
	}
	tracking.WriteProcess(n, tracking.Written{})
	if n.ModelSeen != "" || n.ModelShown != "" {
		t.Errorf("a new process keeps the old screen: %+v", n)
	}
}

func TestTheRestartsLineSaysWhichModelItLeft(t *testing.T) {
	n := &tree.Node{ModelWas: "was on Grok 4.7, started on grok-5"}
	left := saidModel(tracking.Left{Name: "lit"}, n)
	if n.ModelWas != "" || left.Words() != ", was on Grok 4.7, started on grok-5" {
		t.Errorf("words %q, still kept %q", left.Words(), n.ModelWas)
	}
	run := &restartRun{Items: make([]restartItem, 2), Done: []string{"lit", "keen"}, CameBack: []tracking.Left{left, {Name: "keen"}}}
	if got := run.finalNotice(); !strings.HasSuffix(got, "; lit was on Grok 4.7, started on grok-5") {
		t.Errorf("notice %q", got)
	}
}
