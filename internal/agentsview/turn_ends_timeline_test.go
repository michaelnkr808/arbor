package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAnUnseenTurnIsATurnInTheTimelineOnce(t *testing.T) {
	at := time.Now()
	seen := turnSeen{Key: "k", Name: "oc", Dir: "/w", Read: turnIdle}
	ag := turnAgents{}
	ag.step([]turnSeen{seen}, at)
	seen.Unseen = true
	edges := ag.step([]turnSeen{seen}, at)
	if len(edges) != 2 || edges[0].Edge != workspace.TurnEdgeStart || edges[1].Edge != workspace.TurnEdgeEnd || len(edges[1].Notes) != 1 || !edges[1].Unclear || edges[0].Fresh {
		t.Errorf("edges %+v", edges)
	}
	seen.Unseen = false
	if more := ag.step([]turnSeen{seen}, at); len(more) != 0 {
		t.Errorf("a turn is counted again: %+v", more)
	}
}
