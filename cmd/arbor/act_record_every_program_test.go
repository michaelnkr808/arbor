package main

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
)

func TestActTargetCarriesTheProcessOnRecordForEveryProgramFollowedByName(t *testing.T) {
	const began = "Tue Dec  1 10:00:00 2020"
	checked := 0
	for _, k := range programs.All() {
		if tracking.ListsByProcess(k.Runtime) {
			continue
		}
		checked++
		row := agentsview.HeadlessRow{Row: agentsview.Row{Key: k.RowKey("job"), Runtime: k.Runtime, TmuxName: "job"}, RecordPID: 777, RecordStart: began}
		got, program, why := actTarget(row, "%9")
		want := tmuxdesk.Target{PaneID: "%9", Session: "job", RecordPID: 777, RecordStart: began}
		if why != "" || program != k.Program || got != want {
			t.Errorf("%s: %+v %q %q", k.Name, got, program, why)
		}
	}
	if checked != len(programs.All())-1 {
		t.Errorf("checked %d programs", checked)
	}
}
