package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/programs"
)

// An OpenCode pane that goes says "<name> finished", and the hook's input
// names its program from its row key, not Claude Code's.
func TestAGoneOpenCodePaneNamesOpenCodeInTheHookInput(t *testing.T) {
	m, _, _, _ := newState(t)
	m.agents.OpenCodePanes = []CodexPane{ocPane(CodexWorking)}
	m.queueAgentEvents(common.AgentSet{}, false)
	m.agents.OpenCodePanes = nil
	evs := m.queueAgentEvents(common.AgentSet{}, true)
	if len(evs) != 1 || evs[0].Kind != common.EventEnded || evs[0].Text != "oc finished" || evs[0].Key != "opencode:oc" {
		t.Fatalf("events %+v", evs)
	}
	if a, _ := m.hookAgents()(evs[0]); a.Program != "opencode" || a.Name != "oc" || a.State != ListFinished {
		t.Errorf("hook agent %+v", a)
	}
}

// Every program's event for an agent no longer listed names that program in
// the hook's input, from the row key through the programs table; panes of
// the programs whose screen Arbor does not read fire no event when they go.
func TestTheHookInputNamesEachProgramOfAnAgentNoLongerListed(t *testing.T) {
	m, _, _, _ := newState(t)
	for _, k := range programs.All() {
		key := k.RowKey("gone")
		if k.IsClaudeCode() {
			key = programs.ClaudeKey("S-gone")
		}
		a, _ := m.hookAgents()(common.AgentEvent{Kind: common.EventEnded, Name: "gone", Tmux: "gone", Key: key})
		if a.Program != k.Runtime {
			t.Errorf("%s: hook program %q, want %q", k.ID, a.Program, k.Runtime)
		}
	}
	for _, runtime := range []string{} {
		m.notify.CodexPrev, m.notify.Screens = nil, nil
		m.agents.BasicPanes = []CodexPane{{Name: "b", Runtime: runtime, PaneID: "%8", State: CodexWorking, Created: time.Now()}}
		m.queueAgentEvents(common.AgentSet{}, false)
		m.agents.BasicPanes = nil
		if evs := m.queueAgentEvents(common.AgentSet{}, true); len(evs) != 0 {
			t.Errorf("%s pane gone: %+v", runtime, evs)
		}
	}
}
