package workspace

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestMailForANameGoesToItsRunningAgentAndNotToAPausedOne(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			ws := Open(t.TempDir())
			p, err := ws.AddProject(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			st := tree.NewManager("p").State()
			for id, n := range map[string]*tree.Node{
				"1.1": {Paused: true, Process: tree.Process{TmuxSession: "lyra", TmuxPane: "%7", TmuxPID: 70000}},
				"1.2": {Process: tree.Process{TmuxSession: "lyra", TmuxPane: "%9", TmuxPID: 72000}},
				"1.3": {StoppedByRestart: true, Process: tree.Process{TmuxSession: "lyra", TmuxPane: "%8", TmuxPID: 71000}},
			} {
				n.ID, n.ParentID, n.Type, n.Status, n.AgentRuntime, n.Kept, n.ClaudeID = id, tree.RootID, tree.NodeAgent, tree.StatusIdle, k.Runtime, true, "lyra"
				st.Nodes[id] = n
				st.Nodes[tree.RootID].ChildrenIDs = append(st.Nodes[tree.RootID].ChildrenIDs, id)
			}
			if err := tree.Save(ws.SessionPath(p.ID), st); err != nil {
				t.Fatal(err)
			}
			for range 40 {
				got, err := ws.MailMembers()
				if err != nil {
					t.Fatal(err)
				}
				if len(got) != 1 || got[0].Pane != "%9" || got[0].PanePID != 72000 {
					t.Fatalf("lyra's mail goes to %+v", got)
				}
			}
		})
	}
}
