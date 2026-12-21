package mcpview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/testkit"
)

// testClaudeRoot is the run's temp folder, where TestMain points
// CLAUDE_CONFIG_DIR and HOME.
var testClaudeRoot string

// TestMain points CLAUDE_CONFIG_DIR and HOME at empty folders of the run, so
// a reader that falls back on them never reaches the owner's own Claude
// files.
func TestMain(m *testing.M) {
	unhide := testkit.HideFromPath("claude", "codex", "opencode", "grok", "agy", "muse")
	tmp, err := os.MkdirTemp("", "arbtest-mcpview")
	if err != nil {
		panic(err)
	}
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

// Claude's file, as the environment of a test names it, is inside the run's
// temp folder.
func TestTheClaudeReaderStaysInTheTempFolder(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, path := range []string{ClaudeFile(os.Getenv("CLAUDE_CONFIG_DIR"), home), ClaudeFile("", home)} {
		if !strings.HasPrefix(path, testClaudeRoot+string(filepath.Separator)) {
			t.Fatalf("Claude's file %s is outside the test's temp folder %q", path, testClaudeRoot)
		}
	}
}
