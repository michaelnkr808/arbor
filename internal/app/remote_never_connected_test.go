package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
)

func TestAConnectionThatWasNeverMadeSentNothing(t *testing.T) {
	const why = "ssh: connect to host studio.local port 22: Connection refused"
	for _, act := range []string{machines.ActReply, machines.ActAnswer} {
		for _, never := range []bool{true, false} {
			g := newGuardScene(t, false)
			err := &machines.ActError{Phase: machines.Unreachable, Dest: "studio.local", Reason: why, NeverConnected: never}
			g.m.remoteActDone(remoteActDoneMsg{machine: "studio", name: "alpha", act: act, err: err})
			nothing := map[string]string{machines.ActReply: "Not sent to alpha on studio: ", machines.ActAnswer: "Nothing chosen for alpha on studio: "}[act]
			nothing += "can't reach studio.local: " + why
			if got := strings.Contains(g.m.notice, nothing); got != never {
				t.Errorf("%s, never connected %v: notice %q", act, never, g.m.notice)
			}
			if got := strings.Contains(g.m.notice, "may have arrived"); got == never {
				t.Errorf("%s, never connected %v: notice %q", act, never, g.m.notice)
			}
		}
	}
}
