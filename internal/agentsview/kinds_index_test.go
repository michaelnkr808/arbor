package agentsview

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The real index builders (the State's trackIndex with a host that builds
// none, and the report's recordOf) leave a record of a program Arbor does
// not know out of the index, even one holding the very process a Claude
// listing shows; the same record with Claude's word binds it, so the rig
// reaches the binding.
func TestTheIndexBuildersLeaveAnUnknownRecordOut(t *testing.T) {
	for _, word := range []string{"zzz", "opencode", "", tree.RuntimeClaude} {
		r, _ := labelRig(t)
		a := &r.s.agents
		rec, err := r.h.tree.AddAgentNode(tree.RootID, "s1", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		rec.AgentRuntime = word
		s1 := a.Sessions[0]
		a.PanePIDs = map[string]int{"s1": s1.PID}
		a.restore.starts = map[string]string{"s1": "S-s1"}
		a.restore.server, a.restore.serverOK = "srv", true
		tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: a.TmuxNames["s1"], ID: a.TmuxPanes["s1"], First: tracking.Proc{PID: s1.PID, Start: "S-s1"}}, At: time.Now()})
		claude := word == "" || word == tree.RuntimeClaude
		before, _ := json.Marshal(rec)

		if _, ok := r.s.host.(trackIndexer); ok {
			t.Fatal("the rig's host builds its own index: the test would not reach trackIndex's builder")
		}
		_, node, ok := r.s.trackIndex().Record(tracking.Local, "s1")
		if bound := ok && node == rec.ID; bound != claude {
			t.Errorf("word %q: trackIndex binds the listing to the record: %v", word, bound)
		}

		h := &headlessHost{project: r.s.host.Project(), tree: r.h.tree, st: r.s}
		_, n := h.recordOf("s1")
		if bound := n != nil && n.ID == rec.ID; bound != claude {
			t.Errorf("word %q: the report's recordOf binds the listing to the record: %v", word, bound)
		}
		if after, _ := json.Marshal(rec); !claude && !bytes.Equal(before, after) {
			t.Errorf("word %q: building the index changed the record", word)
		}
	}
}
