package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
)

func TestARemoteAnswerWhoseConnectionWasLostMayHaveArrived(t *testing.T) {
	for name, c := range map[string]struct {
		phase     machines.Phase
		want, not string
	}{
		"no answer":            {machines.Unreachable, "No answer from studio: your answer to alpha may have arrived", "Nothing chosen"},
		"an older Arbor there": {machines.VersionMismatch, "Nothing chosen for alpha on studio", "may have arrived"},
		"no Arbor there":       {machines.NotInstalled, "Nothing chosen for alpha on studio", "may have arrived"},
		"ssh wants a login":    {machines.NeedsLogin, "Nothing chosen for alpha on studio", "may have arrived"},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGuardScene(t, false)
			stub := stubAct(t, func(r machines.ActRequest) (machines.ActResult, error) {
				if r.Act == machines.ActPrompt {
					return machines.ActResult{Version: machines.ActVersion, Done: true, Said: "alpha asks", Block: "Go on?\n1. Yes\n2. No",
						Options: []machines.ActOption{{Number: 1, Label: "Yes"}, {Number: 2, Label: "No"}}}, nil
				}
				return machines.ActResult{}, &machines.ActError{Phase: c.phase, Dest: "studio.local", Reason: "no answer within 45s"}
			})
			g.pressOn(t, alphaRow, "A")
			if g.m.remote.mode != remoteAnswer {
				t.Fatalf("A: mode %v, notice %q", g.m.remote.mode, g.m.notice)
			}
			g.m.gate.quiet, g.m.letterHold = true, false
			g.pressOn(t, alphaRow, "1")
			if len(stub.sent()) != 2 || g.m.remote.open() {
				t.Fatalf("sent %d, open %v", len(stub.sent()), g.m.remote.open())
			}
			if !strings.Contains(g.m.notice, c.want) || strings.Contains(g.m.notice, c.not) {
				t.Errorf("notice %q", g.m.notice)
			}
			if name == "no answer" && !strings.HasSuffix(g.m.notice, "Look at alpha before answering it again") {
				t.Errorf("notice %q", g.m.notice)
			}
		})
	}
}
