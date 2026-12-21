package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/mcpview"
	"github.com/michaelnkr808/arbor/internal/testkit"
)

// testClaudeRoot is the run's temp folder, where TestMain points
// CLAUDE_CONFIG_DIR and HOME.
var testClaudeRoot string

// The file arbor mcp reads Claude Code's own servers from, as the real
// command finds it, is inside the run's temp folder.
func TestTheClaudeReaderStaysInTheTempFolder(t *testing.T) {
	ops := realMCPOps(t.TempDir())
	for _, path := range []string{mcpview.ClaudeFile(ops.ClaudeConfigDir, ops.UserHome), mcpview.ClaudeFile("", ops.UserHome)} {
		if testClaudeRoot == "" || !strings.HasPrefix(path, testClaudeRoot+string(filepath.Separator)) {
			t.Fatalf("Claude's file %s is outside the test's temp folder %q", path, testClaudeRoot)
		}
	}
}

// TestMain points the temp folder at a throwaway one. Opening a project makes
// a socket, and for a long Arbor home path it goes in the temp folder (see
// bridge.SocketPath); the tests must not leave those files in the real one.
func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	tmp, err := os.MkdirTemp("", "arbtest")
	if err != nil {
		panic(err)
	}
	os.Setenv("TMPDIR", tmp)
	// arbor mcp reads Claude Code's own .claude.json (in CLAUDE_CONFIG_DIR,
	// else in HOME): no test reads the owner's real one.
	testClaudeRoot = tmp
	for env, dir := range map[string]string{"CLAUDE_CONFIG_DIR": "claude-config", "HOME": "home"} {
		path := filepath.Join(tmp, dir)
		if err := os.MkdirAll(path, 0o700); err != nil {
			panic(err)
		}
		os.Setenv(env, path)
	}
	code := m.Run()
	unhide()
	os.RemoveAll(tmp)
	os.Exit(code)
}
