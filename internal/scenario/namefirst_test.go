package scenario

import (
	"strings"
	"testing"
)

// A fresh agent started with c runs claude with --name set to its tmux
// session name from its first minute, so other agents message it by that name.
// It used to start without --name (only a fork and a start again had it).
func TestAFreshStartIsNamedAfterItsSession(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	want := " --name " + name
	for _, l := range strings.Split(d.Calls(), "\n") {
		if _, args, ok := strings.Cut(l, " :: "); ok && strings.Contains(" "+args+" ", want+" ") {
			return
		}
	}
	t.Errorf("no call of the stand-in has%s\n%s", want, d.Calls())
}
