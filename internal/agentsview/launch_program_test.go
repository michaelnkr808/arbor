package agentsview

import "testing"

func TestParseLaunchReadsEveryClaudeTheAnswerPathTakes(t *testing.T) {
	for _, argv := range [][]string{
		{"/home/me/realbin/claude.real", "--model", "sonnet"},
		{"claude", "--model", "sonnet"},
		{"/usr/local/bin/claude-code", "--model", "sonnet"},
		{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js", "--model", "sonnet"},
		{"bun", "/opt/claude/run.js", "--model", "sonnet"},
	} {
		l, why := ParseLaunch(argv)
		if why != "" || l.Model != "sonnet" {
			t.Errorf("%q: %+v, %q", argv, l, why)
		}
	}
	for _, argv := range [][]string{
		{"/usr/bin/sh", "/home/me/wrap/claude", "--model", "sonnet"},
		{"claude.", "--model", "sonnet"},
		{"claudex", "--model", "sonnet"},
		{"python3", "claude.py", "--model", "sonnet"},
		{},
	} {
		if _, why := ParseLaunch(argv); why != "can't read how it was started" {
			t.Errorf("%q is read as a claude: %q", argv, why)
		}
	}
}
