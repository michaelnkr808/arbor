package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// PruneMCP keeps a handed-out file a running process names, removes one
// nothing names, and removes nothing when the process table can't be read.
func TestPruneMCPReadsTheProcessTable(t *testing.T) {
	was, wasManaged := processCommands, workspace.ManagedMCPPaths
	t.Cleanup(func() { processCommands, workspace.ManagedMCPPaths = was, wasManaged })
	workspace.ManagedMCPPaths = nil
	ws := workspace.Open(t.TempDir())
	old := filepath.Join(ws.MCPDir(), "0123456789abcdef.json")
	plant := func() {
		_ = os.MkdirAll(ws.MCPDir(), 0o700)
		_ = os.WriteFile(old, []byte("{}"), 0o600)
		then := time.Now().Add(-time.Hour)
		_ = os.Chtimes(old, then, then)
	}
	exists := func() bool { _, err := os.Stat(old); return err == nil }

	plant()
	processCommands = func() ([]string, error) { return nil, errors.New("ps failed") }
	PruneMCP(context.Background(), ws)
	if !exists() {
		t.Fatal("removed although the process table could not be read")
	}
	processCommands = func() ([]string, error) { return []string{"claude --mcp-config " + old + " --name a"}, nil }
	PruneMCP(context.Background(), ws)
	if !exists() {
		t.Fatal("removed although a running agent names it")
	}
	processCommands = func() ([]string, error) { return []string{"claude --name a"}, nil }
	PruneMCP(context.Background(), ws)
	if exists() {
		t.Fatal("kept although nothing names it")
	}
}
