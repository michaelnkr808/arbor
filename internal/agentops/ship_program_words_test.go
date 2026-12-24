package agentops

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestShipSaysASummaryIsNotBuiltForTheProgram(t *testing.T) {
	for _, id := range []string{programs.IDGrok, programs.IDAntigravity, programs.IDMuse} {
		k := programs.ByID(id)
		r := newFoldRig(t, true)
		r.child.AgentRuntime = k.Runtime
		r.child.ClaudeID, r.child.LiveKey = "add-b", k.RowKey("add-b")
		r.ship(t)
		if !strings.Contains(r.h.notice, "Arbor hasn't built pull request summaries for "+k.Name+" yet") {
			t.Errorf("%s: %q", k.Name, r.h.notice)
		}
	}
}
