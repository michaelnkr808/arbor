package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func endedRecordEvents(t *testing.T, runtime string, why endWhy) []string {
	t.Helper()
	st, h := newState(t, newFakeProvider())
	n, err := h.tree.AddAgentNode(tree.RootID, "oc-1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.ClaudeName, n.AgentRuntime = true, "oc-1", runtime
	st.dropAgentNode(n, why)
	return h.events
}

func TestTheEndedRecordLineNamesTheProgramAndDoesNotSayRemoved(t *testing.T) {
	events := endedRecordEvents(t, "opencode", recordKept)
	if len(events) != 1 {
		t.Fatalf("events = %q", events)
	}
	line := events[0]
	if strings.Contains(line, "Claude") || strings.Contains(line, "removed") || !strings.Contains(line, "OpenCode") || !strings.Contains(line, "oc-1") {
		t.Errorf("line = %q", line)
	}
}

func TestTheEndedRecordLineOfAClaudeAgentIsAsBefore(t *testing.T) {
	events := endedRecordEvents(t, "claude", processGone)
	if len(events) != 1 || events[0] != "Claude session \"oc-1\" removed" {
		t.Errorf("events = %q", events)
	}
}

func TestTheSeenLineNamesTheProgram(t *testing.T) {
	for runtime, want := range map[string]string{"opencode": "OpenCode agent \"oc-1\" needs you", "claude": "Claude session \"oc-1\" needs you"} {
		st, h := newState(t, newFakeProvider())
		n, err := h.tree.AddAgentNode(tree.RootID, "oc-1", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		n.Kept, n.ClaudeName, n.AgentRuntime, n.ClaudeState = true, "oc-1", runtime, "working"
		st.followAgent(n, "needs-you")
		if len(h.events) != 1 || h.events[0] != want {
			t.Errorf("%s: events = %q, want %q", runtime, h.events, want)
		}
	}
}

func TestTheEndedRecordLineSaysTheProcessIsGoneWhenItIs(t *testing.T) {
	events := endedRecordEvents(t, "opencode", processGone)
	if len(events) != 1 || !strings.Contains(events[0], "OpenCode agent \"oc-1\"") || !strings.Contains(events[0], "its process is gone") || strings.Contains(events[0], "not stopped") {
		t.Errorf("events = %q", events)
	}
}

func TestARecordEndedByTheRuleSaysItsProcessIsGone(t *testing.T) {
	st, h := newState(t, newFakeProvider())
	n, err := h.tree.AddAgentNode(tree.RootID, "oc-1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.Kept, n.ClaudeName, n.AgentRuntime = true, "oc-1", "opencode"
	st.endRecord(n, nil)
	if len(h.events) != 1 || !strings.Contains(h.events[0], "its process is gone") {
		t.Errorf("events = %q", h.events)
	}
}
