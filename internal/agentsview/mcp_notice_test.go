package agentsview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// mcpNoticeState is the Agents view over an Arbor home whose mcp.json holds
// text at mode, with Arbor handing servers to its agents.
func mcpNoticeState(t *testing.T, text string, mode os.FileMode) (*State, *fakeHost) {
	t.Helper()
	wasHook, wasManaged := tmuxdesk.MCPConfigFor, workspace.ManagedMCPPaths
	t.Cleanup(func() { tmuxdesk.MCPConfigFor, workspace.ManagedMCPPaths = wasHook, wasManaged })
	workspace.ManagedMCPPaths = []string{filepath.Join(t.TempDir(), "managed-mcp.json")}
	ws := workspace.Open(t.TempDir())
	tmuxdesk.MCPConfigFor = MCPHook(ws)
	if err := os.WriteFile(ws.MCPPath(), []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	_ = os.Chmod(ws.MCPPath(), mode)
	h := &fakeHost{ws: ws, tree: tree.NewManager("root"), view: common.ViewAgents}
	return &State{host: h}, h
}

const mcpTwoGood = `{"version": 1, "servers": {"a": {"all": true, "server": {"command": "x"}}, "b": {"all": true, "server": {"command": "y"}}}}`

// With a managed-mcp.json in place no agent gets the flag, and the status
// bar says why.
func TestMCPNoticeSaysAManagedListStopsTheFlag(t *testing.T) {
	s, h := mcpNoticeState(t, mcpTwoGood, 0o600)
	_ = os.WriteFile(workspace.ManagedMCPPaths[0], []byte("{}"), 0o644)
	if path := tmuxdesk.MCPConfigFor("", ""); path != "" {
		t.Fatalf("handed %q under a managed list", path)
	}
	s.checkMCP()
	if !strings.Contains(h.notice, "managed-mcp.json is in place ("+workspace.ManagedMCPPaths[0]+")") || !strings.Contains(h.notice, "Arbor passes none") {
		t.Fatalf("notice %q", h.notice)
	}
}

// Entries left out are counted, with one pointer to arbor mcp for the
// reasons; once they are fixed the notice goes.
func TestMCPNoticeCountsLeftOutServersAndClears(t *testing.T) {
	s, h := mcpNoticeState(t, `{"servers": {"ok": {"all": true, "server": {"command": "x"}}, "b1": {"server": {}}, "b2": {"server": {"Command": "x"}}}}`, 0o600)
	s.checkMCP()
	if h.notice != "2 servers of mcp.json are left out (arbor mcp says more)" {
		t.Fatalf("notice %q", h.notice)
	}
	_ = os.WriteFile(h.ws.MCPPath(), []byte(mcpTwoGood), 0o600)
	s.checkMCP()
	if h.notice != "" {
		t.Fatalf("not cleared: %q", h.notice)
	}
	// Another notice that took its place is left alone.
	_ = os.WriteFile(h.ws.MCPPath(), []byte(`{"servers": {"b1": {"server": {}}}}`), 0o600)
	s.checkMCP()
	h.notice = "Started bk3"
	_ = os.WriteFile(h.ws.MCPPath(), []byte(mcpTwoGood), 0o600)
	s.checkMCP()
	if h.notice != "Started bk3" {
		t.Fatalf("notice %q", h.notice)
	}
}

// A list others could read is made private by the first start that reads
// it; the status bar says so, next to left-out entries, until it has stayed
// there a whole poll (a start's own notice can replace it at once), and
// then not again.
func TestMCPNoticeSaysOnceThatTheListWasMadePrivate(t *testing.T) {
	s, h := mcpNoticeState(t, `{"servers": {"a": {"all": true, "server": {"command": "x"}}, "b1": {"server": {}}}}`, 0o644)
	s.checkMCP() // the left-out notice, as before the start
	if path := tmuxdesk.MCPConfigFor("", ""); path == "" {
		t.Fatal("no file handed")
	}
	h.notice = "Started bk3"
	s.checkMCP()
	if !strings.Contains(h.notice, "made it private (0600)") || !strings.Contains(h.notice, "1 server of mcp.json is left out") {
		t.Fatalf("notice %q", h.notice)
	}
	h.notice = "Started bk4" // replaced before it could be read: shown again
	s.checkMCP()
	if !strings.Contains(h.notice, "made it private (0600)") {
		t.Fatalf("notice %q", h.notice)
	}
	s.checkMCP() // it stayed a whole poll: seen
	h.notice = "Started bk5"
	s.checkMCP()
	if h.notice != "Started bk5" {
		t.Fatalf("said again: %q", h.notice)
	}
}
