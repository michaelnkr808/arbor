package tmuxdesk

import (
	"path/filepath"
	"strings"
)

func ClaudeAt(argv []string) int {
	if len(argv) == 0 {
		return -1
	}
	if claudeName(filepath.Base(argv[0])) {
		return 0
	}
	switch filepath.Base(argv[0]) {
	case "node", "nodejs", "bun":
		if len(argv) > 1 && (filepath.Base(argv[1]) == "cli.js" || strings.Contains(strings.ToLower(argv[1]), "claude")) {
			return 1
		}
	}
	return -1
}

func IsClaudeDaemon(line string) bool {
	argv := strings.Fields(line)
	at := ClaudeAt(argv)
	return at >= 0 && at+1 < len(argv) && argv[at+1] == "daemon"
}

func claudeName(base string) bool {
	return base == "claude" || base == "claude-code" || len(base) > len("claude.") && strings.HasPrefix(base, "claude.")
}
