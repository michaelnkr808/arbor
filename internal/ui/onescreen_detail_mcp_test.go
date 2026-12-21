package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOneDetailDrawsTheMCPLinesAndStaysAsBeforeWithout(t *testing.T) {
	plain := RenderOneDetail(OneDetail{Name: "cx1", Note: "A Codex agent."}, 60, 20)
	with := RenderOneDetail(OneDetail{Name: "cx1", Note: "A Codex agent.", MCP: []string{"MCP servers handed", "  fs: started", "  gh: handed (remote, no status; may need a sign-in)", "arbor tools: connected"}}, 60, 20)
	if len(plain) != 20 || len(with) != 20 {
		t.Fatalf("heights %d %d", len(plain), len(with))
	}
	text := ansi.Strip(strings.Join(with, "\n"))
	for _, want := range []string{"MCP servers handed", "fs: started", "gh: handed (remote, no status; may need a sign-in)", "arbor tools: connected"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	if strings.Contains(ansi.Strip(strings.Join(plain, "\n")), "MCP") {
		t.Errorf("MCP lines with none given:\n%s", strings.Join(plain, "\n"))
	}
	if named := ansi.Strip(strings.Join(RenderOneDetail(OneDetail{MCP: []string{"MCP servers: none handed"}}, 60, 20), "\n")); strings.Contains(named, "cx1") || !strings.Contains(named, "MCP servers: none handed") {
		t.Errorf("a detail with no name:\n%s", named)
	}
	if !strings.Contains(text, "↵ open it") {
		t.Errorf("the last line is gone:\n%s", text)
	}
}
