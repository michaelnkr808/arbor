package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestTheDeskClosesEveryProgramsAgentForAnotherComputer(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.Name, func(t *testing.T) {
			r := stateRigOf(t, k.ID)
			key, pane := closeTarget(t, r.m, r.name)
			if err := RequestRemoteClose(r.m.ws.Home(), pane, key, "t", time.Now()); err != nil {
				t.Fatal(err)
			}
			feed(r.m, r.m.remoteCloseLook(time.Now()))
			if said, done, ok := RemoteCloseAnswer(r.m.ws.Home(), pane, "t"); !ok || !done {
				t.Errorf("the answer: %q, done %v, answered %v, notice %q", said, done, ok, r.m.notice)
			}
		})
	}
}
