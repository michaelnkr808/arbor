package agentsview

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Review: the autopilot's usage hard stop pauses agents, so it is a stop
// path too: an agent whose record Arbor wrote while ps could not read its
// process is not stopped until a poll has read it.
func TestTheHardStopLeavesAnAgentOfUnknownIdentity(t *testing.T) {
	s, h, _, _ := newState(t)
	n, err := h.tree.AddAgentNode(tree.RootID, "q1", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "q1", ID: "%1", First: tracking.Proc{PID: 77, Start: ""}}, At: time.Now()})
	s.RefreshNameClaims()
	err = s.Pauser().Pause(context.Background(), "q1", "%1", 77)
	if err == nil || !strings.Contains(err.Error(), tracking.UnknownIdentityWords) {
		t.Errorf("Pause = %v, want %q", err, tracking.UnknownIdentityWords)
	}
}
