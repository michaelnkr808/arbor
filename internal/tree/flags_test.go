package tree

import (
	"encoding/json"
	"strings"
	"testing"
)

// AgentFlags is saved with the node, and a file without it reads as no flags.
func TestAgentFlagsAreSavedAndOldFilesReadAsNone(t *testing.T) {
	n := Node{ID: "n1", Type: NodeAgent, AgentFlags: "--add-dir /data"}
	data, err := json.Marshal(n)
	if err != nil || !strings.Contains(string(data), `"agent_flags":"--add-dir /data"`) {
		t.Fatalf("saved as %s (%v)", data, err)
	}
	var back Node
	if err := json.Unmarshal(data, &back); err != nil || back.AgentFlags != "--add-dir /data" {
		t.Errorf("read back %+v (%v)", back, err)
	}
	var old Node
	if err := json.Unmarshal([]byte(`{"id":"n2","type":"agent"}`), &old); err != nil || old.AgentFlags != "" {
		t.Errorf("old file: %+v (%v)", old, err)
	}
	if data, _ := json.Marshal(Node{ID: "n3"}); strings.Contains(string(data), "agent_flags") {
		t.Errorf("an empty field was written: %s", data)
	}
}
