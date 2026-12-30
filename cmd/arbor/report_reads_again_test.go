package main

import (
	"io"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestListAndReportReadTheSavedAgentsAtEveryLook(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			home := noClaudeRig(t, "codex", "#!/bin/sh\nexit 0\n")
			project := saveInOnlyProject(t, home)
			t.Chdir(project.Path)
			saves := func(paused ...string) {
				t.Helper()
				m := tree.NewManager("Root")
				for _, name := range paused {
					n, err := m.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
					if err != nil {
						t.Fatal(err)
					}
					n.AgentRuntime, n.ClaudeID, n.Kept, n.Paused = k.Runtime, name, true, true
				}
				if err := tree.Save(workspace.Open(home).SessionPath(project.ID), m.State()); err != nil {
					t.Fatal(err)
				}
			}
			saves("ag")
			list, err := openListPoll(home, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			defer list.Close()
			report, err := openHeadless(home)
			if err != nil {
				t.Fatal(err)
			}
			defer report.Close()
			says := func(when string, want int) {
				t.Helper()
				for command, h := range map[string]*agentsview.Headless{"list": list, "report": report} {
					if !h.Poll() {
						t.Fatalf("%s %s: it did not look", command, when)
					}
					if got := listRows(h.Rows()); len(got) != want {
						t.Errorf("%s %s: %+v, want %d agents", command, when, got, want)
					}
				}
			}
			says("while one is paused", 1)
			saves()
			says("after its record went", 0)
			saves("ag", "other")
			says("after two were paused", 2)
		})
	}
}
