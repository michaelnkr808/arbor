package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestOwnOutputShowsOnlyTheAgentsOwnConversationID(t *testing.T) {
	const own, other = "0a4b2298-1c3d-4e5f-8a9b-0c1d2e3f4a5b", "5d6e7f80-9a1b-4c2d-8e3f-4a5b6c7d8e9f"
	raw := "ARBOR_AGENT_CONVERSATION=" + own + "\nHEROKU_API_KEY=" + other
	var o ownOutput
	o.Head, o.Total = []byte(raw), int64(len(raw))
	log := ownLogOutput(o, own)
	if !strings.Contains(log, own) || strings.Contains(log, other) || !strings.Contains(log, "HEROKU_API_KEY=[hidden]") {
		t.Errorf("log = %q", log)
	}
	if log := ownLogOutput(o, ""); strings.Contains(log, own) || strings.Contains(log, other) {
		t.Errorf("with no conversation both must be hidden: %q", log)
	}
	one := "id " + own + " key " + other
	o.Head, o.Total = []byte(one), int64(len(one))
	line, _ := ownSummary(workspace.OwnCommand{Name: "x"}, ownTarget{shown: "on a", conversation: own}, ownResult{Out: o})
	if !strings.Contains(line, own) || strings.Contains(line, other) {
		t.Errorf("line = %q", line)
	}
}
