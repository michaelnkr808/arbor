package main

import (
	"strings"
	"testing"
)

func TestMCPListSaysWhichProgramsGetTheList(t *testing.T) {
	ops, _ := mcpTestOps(t, "", "")
	code, out, _ := runMCPText(nil, ops)
	if code != 0 {
		t.Fatalf("code %d: %s", code, out)
	}
	for _, want := range []string{"Claude Code, Codex, OpenCode and Muse Code agents", "Grok and Antigravity keep their own list", "MCP tab"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in %s", want, out)
		}
	}
	if strings.Contains(out, "Codex agents don't") {
		t.Errorf("still says Codex gets none: %s", out)
	}
}
