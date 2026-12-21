package agentsview

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestParseLaunchDropsArborsOwnMCPFileOnly(t *testing.T) {
	was := tmuxdesk.MCPConfigDir
	tmuxdesk.MCPConfigDir = "/home/arbor/mcp"
	defer func() { tmuxdesk.MCPConfigDir = was }()
	argv := []string{"claude", "--model", "opus", "--mcp-config", "/home/arbor/mcp/0123.json", "--mcp-config", "/mine.json", "--resume", "id-1"}
	l, why := ParseLaunch(argv)
	if why != "" {
		t.Fatal(why)
	}
	if l.Model != "opus" || !slices.Equal(l.Flags, []string{"--mcp-config", "/mine.json"}) {
		t.Fatalf("got %+v", l)
	}
	l, why = ParseLaunch([]string{"claude", "--mcp-config=/home/arbor/mcp/0123.json", "--resume", "id-1"})
	if why != "" || len(l.Flags) != 0 {
		t.Fatalf("got %+v %q", l, why)
	}
}
