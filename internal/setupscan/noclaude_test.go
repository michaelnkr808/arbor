package setupscan

import (
	"strings"
	"testing"
)

func claudeRequirement(t *testing.T, w *world) Requirement {
	t.Helper()
	for _, q := range Scan(w.sys()).Requirements {
		if q.Name == "claude" {
			return q
		}
	}
	t.Fatal("no claude requirement")
	return Requirement{}
}

func TestClaudeIsOptionalWhenAnotherAgentProgramIsThere(t *testing.T) {
	w := newWorld(t)
	w.have["claude"] = false
	w.have["grok"] = true
	q := claudeRequirement(t, w)
	if q.Status != Missing || !q.Optional || !strings.Contains(q.Detail, "Grok Build") {
		t.Errorf("claude with Grok Build there = %+v", q)
	}
	w.have["grok"] = false
	if q := claudeRequirement(t, w); q.Status != Missing || q.Optional {
		t.Errorf("claude with no agent program at all = %+v", q)
	}
}
