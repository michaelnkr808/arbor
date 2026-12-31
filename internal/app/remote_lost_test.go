package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/machines"
)

func TestARemoteActionWhoseConnectionWasLostSaysWhatMayHaveHappened(t *testing.T) {
	const why = "Connection to studio.local closed by remote host."
	for act, c := range map[string]struct{ lost, look, nothing string }{
		machines.ActReply:   {"your reply to alpha may have arrived", "Look at alpha before sending it again", "Not sent to alpha on studio: "},
		machines.ActAnswer:  {"your answer to alpha may have arrived", "Look at alpha before answering it again", "Nothing chosen for alpha on studio: "},
		machines.ActClose:   {"alpha may be closing there", "Look at alpha before closing it again", "Not closed: alpha on studio: "},
		machines.ActStart:   {"the agent you asked for in alpha may have started there", "Look at alpha's agents there before starting another", "Not started in alpha on studio: "},
		machines.ActPrompt:  {"", "", "Couldn't read alpha's question on studio: "},
		machines.ActChoices: {"", "", "Couldn't ask studio what can start in alpha: "},
	} {
		for name, err := range map[string]*machines.ActError{
			"lost":            {Phase: machines.Unreachable, Reason: why},
			"never connected": {Phase: machines.Unreachable, Reason: why, NeverConnected: true},
			"no Arbor there":  {Phase: machines.NotInstalled},
		} {
			g := newGuardScene(t, false)
			err.Dest = "studio.local"
			g.m.remoteActDone(remoteActDoneMsg{machine: "studio", name: "alpha", act: act, err: err})
			want := c.nothing + err.Error()
			if name == "lost" && c.lost != "" {
				want = "No answer from studio: " + c.lost + " (" + err.Error() + "). " + c.look
			}
			if got := g.m.notice; !strings.HasPrefix(got, want) {
				t.Errorf("%s, %s: %q, want %q", act, name, got, want)
			}
		}
	}
}
