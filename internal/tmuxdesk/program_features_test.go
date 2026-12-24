package tmuxdesk

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheTableSaysWhichProgramsAreHandedServersAndTools(t *testing.T) {
	for _, k := range programs.All() {
		handed := k.IsClaudeCode() || mcpProgramOf(k) != ""
		if k.Has(programs.MCPServers) != handed || k.Has(programs.ArborTools) != handed {
			t.Errorf("%s: handed %v, table says servers %v and tools %v", k.Name, handed, k.Has(programs.MCPServers), k.Has(programs.ArborTools))
		}
	}
}
