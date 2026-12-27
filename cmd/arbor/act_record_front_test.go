package main

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
)

func TestActTargetCarriesTheProcessOnRecord(t *testing.T) {
	row := agentsview.HeadlessRow{Row: agentsview.Row{Key: "codex:c", Runtime: "codex", TmuxName: "cx"}, RecordPID: 777, RecordStart: "Tue Dec  1 10:00:00 2020"}
	want := tmuxdesk.Target{PaneID: "%9", Session: "cx", RecordPID: 777, RecordStart: "Tue Dec  1 10:00:00 2020"}
	if got, _, why := actTarget(row, "%9"); why != "" || got != want {
		t.Fatalf("%+v %q", got, why)
	}
}
