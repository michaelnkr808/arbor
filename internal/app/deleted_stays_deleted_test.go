package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestAnAgentAnotherWindowTookOffDoesNotComeBackFromAnOldList(t *testing.T) {
	const name = "keen"
	ways := []struct {
		name   string
		change func(*tree.Node)
		live   int
		again  bool
	}{
		{"deleted", func(n *tree.Node) {
			n.EndedByYou, n.Status, n.ResumeID, n.GivenID = true, tree.StatusKilled, "", ""
			tracking.Unadopt(n)
			tracking.ClearProcess(n)
		}, 0, true},
		{"folded", func(n *tree.Node) {
			n.EndedByYou, n.Status = true, tree.StatusFolded
		}, 0, true},
		{"paused", func(n *tree.Node) {
			n.Paused, n.ResumeID = true, "conv-paused"
			tracking.Unadopt(n)
			tracking.ClearProcess(n)
		}, 0, true},
		{"closed and started again", func(n *tree.Node) {
			n.ClaudeID, n.ResumeID = "tmux:"+name, "conv-new"
			if !programs.ByRuntime(n.AgentRuntime).IsClaudeCode() {
				n.ClaudeID = name
			}
			tracking.Unadopt(n)
			tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "s", Session: name, ID: "%77", First: tracking.Proc{PID: 7700, Start: "S7700"}}, At: time.Now()})
		}, 1, false},
	}
	for _, k := range programs.All() {
		for _, way := range ways {
			t.Run(k.ID+"/"+way.name, func(t *testing.T) {
				e := newDeskEnv(t)
				if k.IsClaudeCode() {
					e.hostInTmux(name, 1000, 1002)
					e.listing(interactive("conv-old", name, e.a.Path, 1002, "working", "busy"))
				} else {
					e.setSessions(name)
					e.setPanes(name + "\t%5\t" + k.Program + "\t" + e.a.Path + "\t1700000000\t/opt/bin/" + k.Program)
					setCapture(t, "")
					e.listing()
				}
				records := func() (live int, all []*tree.Node) {
					for _, n := range e.m.tree.State().Nodes {
						if n.Type != tree.NodeAgent {
							continue
						}
						all = append(all, n)
						if tracking.LiveClaim(n) {
							live++
						}
					}
					return live, all
				}
				settle(e.m, e.poll(t))
				live, all := records()
				if live != 1 || len(all) != 1 {
					t.Fatalf("%d live of %d records before", live, len(all))
				}
				all[0].Kept = true
				e.m.persist()

				old := runCmdBounded(e.m.agents.PollNow())
				saved := onDisk(t, e.ws, e.a)
				n := saved.Get(all[0].ID)
				if n == nil {
					t.Fatal("the record is not in the file")
				}
				way.change(n)
				if err := tree.Save(e.m.savePath, saved.State()); err != nil {
					t.Fatal(err)
				}
				e.m.Update(old)
				if live, all = records(); live != way.live || len(all) != 1 {
					for _, n := range all {
						t.Logf("%+v", n)
					}
					t.Fatalf("after the old list: %d live of %d records, want %d of 1", live, len(all), way.live)
				}
				if !way.again {
					return
				}
				e.poll(t)
				if live, all = records(); live != 1 {
					t.Errorf("a list read after that still shows it: %d live of %d records, want 1", live, len(all))
				}
			})
		}
	}
}
