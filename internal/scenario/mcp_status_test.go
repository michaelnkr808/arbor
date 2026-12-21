package scenario

import "testing"

// The right pane of an agent says which of Arbor's MCP servers it was handed
// and what became of each, and the first start with a remote server that may
// need a sign-in says so in the status bar once; S then tells the person
// where Claude Code signs in.
func TestRightPaneAndSignInNoticeOfAClaudeAgent(t *testing.T) {
	d, pane := open(t)
	arborToolsOff(d)
	writeMCPList(d, mcpProbeAndSecond)
	name := startAgent(d, pane)
	d.WaitText(pane, "Started "+name)
	d.Keys(pane, "Escape")
	d.WaitText(pane, "second may need a sign-in in Claude Code: press S")
	d.Keys(pane, "S")
	d.WaitText(pane, "Sign in inside Claude Code: type /mcp in its pane and pick second")
	d.WaitText(pane, "MCP servers handed", "probe: handed (Claude Code starts it itself, no status)", "second: handed (remote, no status; may need a sign-in)")
}
