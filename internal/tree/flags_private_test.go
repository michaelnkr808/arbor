package tree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestASecretInTheFlagsIsHeldByThisWindowAndNotByTheFile(t *testing.T) {
	const flags = "--chrome --mcp-config '{\"token\":\"hunter2\"}'"
	path := filepath.Join(t.TempDir(), "session.json")
	old := "{\"root_id\":\"1\",\"active_node_id\":\"1\",\"nodes\":{\"1\":{\"id\":\"1\",\"type\":\"root\",\"status\":\"idle\",\"children_ids\":[\"1.1\"]}," +
		"\"1.1\":{\"id\":\"1.1\",\"parent_id\":\"1\",\"type\":\"agent\",\"status\":\"idle\",\"children_ids\":[],\"claude_id\":\"a\",\"kept\":true,\"launch_lost\":\"--agent\"," +
		"\"agent_flags\":\"--chrome --mcp-config '{\\\"token\\\":\\\"hunter2\\\"}'\"}}}"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func() (*TreeState, *Node) {
		t.Helper()
		st, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return st, st.Nodes["1.1"]
	}
	st, n := load()
	if n.AgentFlags != flags {
		t.Fatalf("flags %q", n.AgentFlags)
	}
	if err := Save(path, st); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "hunter2") {
		t.Errorf("the next save keeps an older Arbor's value: %s, %v", data, err)
	}
	if n.AgentFlags != flags {
		t.Errorf("the save changed what the window holds: %q", n.AgentFlags)
	}
	if _, n := load(); n.AgentFlags != flags || n.LaunchLost != "--agent" {
		t.Errorf("read again in this window: %q, lost %q", n.AgentFlags, n.LaunchLost)
	}
	ForgetHeldFlags()
	if _, n := load(); n.AgentFlags != "--chrome" || n.LaunchLost != "--agent --mcp-config" {
		t.Errorf("read by the next window: %q, lost %q", n.AgentFlags, n.LaunchLost)
	}
}
