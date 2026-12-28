package agentops

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
)

func TestOnlyAProofOfThatVeryProcessMakesAStartArbors(t *testing.T) {
	at := func(id string, pid int) tracking.Pane { return tracking.Pane{ID: id, First: tracking.Proc{PID: pid}} }
	for name, c := range map[string]struct {
		e    AgentEntry
		want bool
	}{
		"its mark":                   {AgentEntry{Marked: at("%4", 40)}, true},
		"a proven start":             {AgentEntry{Proven: tracking.ProvenStart{Pane: at("%4", 40)}}, true},
		"its start entry":            {AgentEntry{StartedHere: true, StartedPane: "%4", StartedPID: 40}, true},
		"no proof":                   {AgentEntry{}, false},
		"a mark of another process":  {AgentEntry{Marked: at("%4", 41)}, false},
		"a mark of another pane":     {AgentEntry{Marked: at("%5", 40)}, false},
		"an entry not started here":  {AgentEntry{StartedPane: "%4", StartedPID: 40}, false},
		"a proof of another process": {AgentEntry{Proven: tracking.ProvenStart{Pane: at("%4", 41)}}, false},
	} {
		if got := arborStarted(c.e, at("%4", 40)); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if arborStarted(AgentEntry{}, tracking.Pane{}) {
		t.Error("no process counts as Arbor's start")
	}
}
