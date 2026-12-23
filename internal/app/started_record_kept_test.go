package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnAgentArborStartedInTheProjectFolderKeepsItsSavedRecordAcrossAReopenWhileItRuns(t *testing.T) {
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		t.Run(k.Runtime, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			e := newDeskEnv(t)
			canStart(e.m)
			name := "cse-" + k.Runtime
			e.m.Update(agentsview.AgentStartedMsg{Name: name, Requested: name, Runtime: k.Runtime, Program: k.Program, ProjectID: e.a.ID, Dir: e.a.Path,
				Pane: "%5", PID: 72000, Start: listedStart, Server: "srv"})
			e.m.agents.Inner().Polling = false
			e.setSessions(name)
			e.setPanes(name + "\t%5\t" + k.Process() + "\t" + e.a.Path + "\t1700000000\t/usr/bin/env /opt/homebrew/bin/" + k.Program)
			setCapture(t, idleScreen)
			e.listing()
			for i := 0; i < agentsview.MissesToRemove+3; i++ {
				e.poll(t)
			}
			saved := func(when string) {
				t.Helper()
				var records []*tree.Node
				for _, n := range onDisk(t, e.ws, e.a).State().Nodes {
					if n.Type == tree.NodeAgent && n.ClaudeID == name {
						records = append(records, n)
					}
				}
				if len(records) != 1 || !records[0].Kept || records[0].Status == tree.StatusKilled || records[0].Process.TmuxPane != "%5" || records[0].Process.TmuxPID != 72000 {
					for _, n := range records {
						t.Logf("record %s: %+v", n.ID, *n)
					}
					t.Fatalf("%s: %d saved records of %s while its pane runs it, want one kept record of the pane Arbor started", when, len(records), name)
				}
			}
			saved("after its start")
			reopen(t, e)
			for i := 0; i < agentsview.MissesToRemove+3; i++ {
				e.poll(t)
			}
			saved("after Arbor was opened again")
		})
	}
}
