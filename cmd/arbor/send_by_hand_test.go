package main

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestSendPromisesOnlyWhatArborCanSeeOfEachProgram(t *testing.T) {
	const waits = "cx's own first message waits for the person to send it: this one goes in after that"
	for _, k := range programs.All() {
		want := waits + ", or once cx has worked since its start."
		if k.ID == programs.IDMuse {
			want = waits + "."
		}
		for name, change := range map[string]func(e *workspace.HeldMessage){
			"stopped":              func(e *workspace.HeldMessage) { e.Stopped = "cx was restarted since" },
			"maybe in its box":     func(e *workspace.HeldMessage) { e.State = workspace.HeldInBox },
			"older than a day":     func(e *workspace.HeldMessage) { e.At = e.At.Add(-25 * time.Hour) },
			"Arbor still sends it": nil,
		} {
			t.Run(k.ID+"/"+name, func(t *testing.T) {
				e := sendEnv(t)
				e.saveAgents(t, e.project.ID, agentRecord("boss", tree.RuntimeClaude, ""), agentRecord("cx", k.Runtime, ""))
				held := workspace.HeldMessage{ID: workspace.NewHeldID(), State: workspace.HeldWaiting, Project: e.project.ID, Agent: "cx", Program: k.Program, Pane: "%3", PID: 42, Process: "42/43", Text: "You are Px.", At: e.now.UTC(), First: true}
				want := want
				if change == nil {
					want = "cx's own first message goes in before it."
				} else {
					change(&held)
				}
				if _, err := e.ws.ChangeHeld(func(all map[string]workspace.HeldMessage) { all[workspace.HeldKey(held.Project, held.Agent)] = held }); err != nil {
					t.Fatal(err)
				}
				if code, out, errOut := e.send("%1", "", "cx", "run the tests"); code != 0 || !strings.Contains(out, want) {
					t.Errorf("code %d, %q %q", code, out, errOut)
				}
			})
		}
	}
}
