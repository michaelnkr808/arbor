package tmuxdesk

import (
	"strings"
	"testing"
)

func namedRule(cols int, name string) string {
	return strings.Repeat("─", cols-len([]rune(name))-3) + " " + name + " ─"
}

func namedIdleScreen(cols int, name string) string {
	return strings.Join([]string{
		"", "", "",
		namedRule(cols, name),
		"❯ ",
		strings.Repeat("─", cols),
		"  ⏸ manual mode on · ? for shortcuts",
	}, "\n")
}

func TestAReplyToAClaudeWithALongNameFindsItsInputLine(t *testing.T) {
	for _, name := range []string{"shorty", "claude-name-24-chars-xxx", "claude-name-25-chars-xxxx", "claude-name-thirty-chars-long1", "claude-name-of-forty-one-characters-xxxxx"} {
		for _, cols := range []int{80, 60} {
			if ok, why := ReplyReady(namedIdleScreen(cols, name), ProgramClaude); !ok {
				t.Errorf("%d columns, %d-character name: refused (%s)", cols, len(name), why)
			}
		}
	}
}

func TestLinesThatAreNotClaudesRuleStayRefused(t *testing.T) {
	long := "claude-name-of-forty-one-characters-xxxxx"
	for _, line := range []string{
		"text with ── some ─ dashes in it and a lot of words around them",
		"├──────────┼──────────┼──────────┤",
		"│ a cell │ another │",
		"--------------------------------------------------------------------------------",
		"  " + namedRule(78, long),
		"⏺ " + namedRule(78, long),
		strings.Repeat("─", 20) + " two ─ labels " + strings.Repeat("─", 20) + " " + long + " ─",
		strings.Repeat("─", 30) + " " + long,
		strings.Repeat("─", 30) + " " + long + " ─ more",
		strings.Repeat("─", 4) + " " + long + " ─",
		strings.Repeat("─", 30) + " " + strings.Repeat("x", 49) + " ─",
		strings.Repeat("─", 30) + " " + long + "  ─",
	} {
		if isRule(line) {
			t.Errorf("taken for a rule: %q", line)
		}
	}
}
