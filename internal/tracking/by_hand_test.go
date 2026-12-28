package tracking

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestOnlyALaterProcessOfARecordCountsAsStartedByHand(t *testing.T) {
	fresh := func(start string) *tree.Node {
		n := &tree.Node{ID: "n", Type: tree.NodeAgent, SkipPermissions: true}
		WriteProcess(n, Written{Pane: Pane{Server: "srv", Session: "keen", ID: "%8", First: Proc{PID: 100, Start: start}}, At: time.Now()})
		return n
	}
	first := fresh("")
	LearnAgain(first, Proc{PID: 100, Start: "S100"}, "srv")
	if !RunsWithSkip(first, Proc{PID: 100, Start: "S100"}, "srv") {
		t.Error("the start read late is no longer the agent's own")
	}
	again := fresh("S100")
	if !RunsWithSkip(again, Proc{PID: 100, Start: "S100"}, "srv") {
		t.Fatal("Arbor's own start does not run with skip")
	}
	for name, p := range map[string]struct {
		proc   Proc
		server string
	}{"another process": {Proc{200, "S100"}, "srv"}, "its pid used again": {Proc{100, "S200"}, "srv"}, "another tmux server": {Proc{100, "S100"}, "srv2"}, "no process": {Proc{}, "srv"}} {
		if RunsWithSkip(again, p.proc, p.server) {
			t.Errorf("%s runs with the record's skip", name)
		}
	}
	LearnAgain(again, Proc{PID: 200, Start: "S200"}, "srv")
	if RunsWithSkip(again, Proc{PID: 200, Start: "S200"}, "srv") {
		t.Error("the agent started again in its pane by the person runs with the record's skip")
	}
	if WriteProcess(again, Written{Pane: Pane{ID: "%9", First: Proc{PID: 300, Start: "S300"}}, At: time.Now()}); !RunsWithSkip(again, Proc{PID: 300, Start: "S300"}, "") {
		t.Error("Arbor's next start does not run with skip")
	}
}
