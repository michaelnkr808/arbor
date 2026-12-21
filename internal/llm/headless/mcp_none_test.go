package headless

import (
	"slices"
	"testing"

	"github.com/michaelnkr808/arbor/internal/llm"
)

// Headless calls (summaries, reviews, the team file's lines) have no tools,
// so MCP servers would only start processes for nothing: they get none of
// the owner's or Arbor's (docs/reference/mcp.md).
func TestHeadlessCallsGetNoMCPServers(t *testing.T) {
	p := &Provider{model: "haiku"}
	for _, req := range []llm.Request{{}, {OneShot: true}, {ForkFrom: "id-1"}} {
		args := p.buildArgs(req)
		if !slices.Contains(args, "--strict-mcp-config") || slices.Contains(args, "--mcp-config") {
			t.Errorf("%+v: %q", req, args)
		}
	}
}
