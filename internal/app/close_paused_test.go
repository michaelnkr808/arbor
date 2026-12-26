package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestCloseOnAnAgentAtRestSaysSoAndWhatToDo(t *testing.T) {
	eachClosingProgram(t, func(t *testing.T, k programs.Kind) {
		h := handedOn(t, k)
		delete(h.m.agents.Inner().Started, h.name)
		for _, want := range []string{"it is paused; w on its row brings it back, then :close closes it", "a restart stopped it; w on its row brings it back, then :close closes it"} {
			n := h.node(t)
			n.Paused, n.StoppedByRestart = !n.Paused, n.Paused
			h.listing(fakeSession{ID: "ag000099", Name: "elsewhere", Cwd: t.TempDir(), State: "idle", Status: "idle", Age: time.Hour, SessionID: "sess-elsewhere"})
			h.setPanes()
			h.poll(t)
			h.m.agents.PointAgentsAt(agentsview.NodeRowKey(h.a.ID, n.ID))
			row, _ := h.m.agents.CursorRow()
			if row.NodeID == "" {
				t.Fatalf("its row is not a record's: %+v", row)
			}
			for _, line := range []string{"close", "close " + row.Name} {
				h.m.notice = ""
				colon(h.m, line)
				if h.m.closing.phase != closeNone || h.m.notice != "Not closed: "+row.Name+": "+want {
					t.Errorf(":%s: phase %v, notice %q", line, h.m.closing.phase, h.m.notice)
				}
			}
		}
	})
}
