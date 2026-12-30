package main

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestAnAnswerFromAnotherComputerSaysAnAgentThatStartsAgainIsStillStarting(t *testing.T) {
	for _, k := range programs.All() {
		row := agentsview.HeadlessRow{Row: agentsview.Row{Key: "node:p:1", NodeID: "1", RecordRuntime: k.Runtime, StartsAgain: true}, Pane: "%7"}
		row.TmuxName = "keen"
		want := "that agent is still starting; try again in a moment"
		if !k.Allows(programs.Reply) {
			want = k.Rule(programs.Reply).Reason
		}
		if target, _, why := actTarget(row, row.Pane); why != want || target.PaneID != "" {
			t.Errorf("%s: pane %q, %q, want %q", k.Name, target.PaneID, why, want)
		}
	}
}
