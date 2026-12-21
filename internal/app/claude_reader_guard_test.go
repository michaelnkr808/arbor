package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/mcpview"
)

// testClaudeRoot is the run's temp folder, where TestMain points
// CLAUDE_CONFIG_DIR and HOME.
var testClaudeRoot string

// The file Claude Code keeps its own MCP servers in, as the MCP tab finds it,
// is inside the run's temp folder: no test reads the owner's real one.
func TestTheClaudeReaderStaysInTheTempFolder(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, path := range []string{mcpview.ClaudeFile(os.Getenv("CLAUDE_CONFIG_DIR"), home), mcpview.ClaudeFile("", home)} {
		if testClaudeRoot == "" || !strings.HasPrefix(path, testClaudeRoot+string(filepath.Separator)) {
			t.Fatalf("Claude's file %s is outside the test's temp folder %q", path, testClaudeRoot)
		}
	}
}
