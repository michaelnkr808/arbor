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

func init() {
	paneMCPPrints = func(context.Context) (map[string]bool, error) { return nil, nil }
}

func TestPruneMCPKeepsTheFileALaunchersFingerprintNames(t *testing.T) {
	was, wasManaged := processCommands, workspace.ManagedMCPPaths
	t.Cleanup(func() { processCommands, workspace.ManagedMCPPaths = was, wasManaged })
	workspace.ManagedMCPPaths = nil
	ws := workspace.Open(t.TempDir())
	old := filepath.Join(ws.MCPDir(), "0123456789abcdef.json")
	_ = os.MkdirAll(ws.MCPDir(), 0o700)
	if err := os.WriteFile(old, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-time.Hour)
	_ = os.Chtimes(old, then, then)
	processCommands = func() ([]string, error) {
		return []string{"/opt/arbor/bin/arbor mcp run --home " + ws.Home() + " 0123456789abcdef fs"}, nil
	}
	PruneMCP(context.Background(), ws)
	if _, err := os.Stat(old); err != nil {
		t.Fatal("removed although a Codex agent's server runs from it")
	}
}

func TestPruneMCPKeepsTheFileALiveAgentsPaneRecordNames(t *testing.T) {
	was, wasPanes, wasManaged := processCommands, paneMCPPrints, workspace.ManagedMCPPaths
	t.Cleanup(func() { processCommands, paneMCPPrints, workspace.ManagedMCPPaths = was, wasPanes, wasManaged })
	workspace.ManagedMCPPaths = nil
	ws := workspace.Open(t.TempDir())
	old := filepath.Join(ws.MCPDir(), "0123456789abcdef.json")
	plant := func() {
		_ = os.MkdirAll(ws.MCPDir(), 0o700)
		if err := os.WriteFile(old, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		then := time.Now().Add(-time.Hour)
		_ = os.Chtimes(old, then, then)
	}
	exists := func() bool { _, err := os.Stat(old); return err == nil }
	processCommands = func() ([]string, error) { return []string{"opencode --standalone"}, nil }

	plant()
	paneMCPPrints = func(context.Context) (map[string]bool, error) { return map[string]bool{"0123456789abcdef": true}, nil }
	PruneMCP(context.Background(), ws)
	if !exists() {
		t.Fatal("removed although a live agent's pane records it")
	}
	paneMCPPrints = func(context.Context) (map[string]bool, error) { return nil, errors.New("tmux failed") }
	PruneMCP(context.Background(), ws)
	if !exists() {
		t.Fatal("removed although the panes could not be read")
	}
	paneMCPPrints = func(context.Context) (map[string]bool, error) { return map[string]bool{"fedcba9876543210": true}, nil }
	PruneMCP(context.Background(), ws)
	if exists() {
		t.Fatal("kept although no pane records it")
	}
}
