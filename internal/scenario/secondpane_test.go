package scenario

import (
	"regexp"
	"strings"
	"testing"
)

var agentRowMark = regexp.MustCompile("[○●]")

func agentRowCount(screen string) int {
	n := 0
	for _, r := range strings.Split(listRows(screen), " / ") {
		if agentRowMark.MatchString(r) {
			n++
		}
	}
	return n
}

func TestRestartBesideAPersonsPane(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	own := strings.TrimSpace(d.Tmux("split-window", "-d", "-t", "="+name+":", "-P", "-F", "#{pane_id} #{pane_pid}", "sh"))
	d.Wait("the person's shell prompt", Timeout, func() bool {
		return strings.Contains(d.Screen(strings.Fields(own)[0]), "$")
	})
	ownScreen := d.Screen(strings.Fields(own)[0])
	selectRow(d, pane, name)
	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name+"-2", old)
	d.WaitText(pane, "Restarted 1 agent, "+name+" as "+name+"-2 (another pane keeps the tmux session "+name+" open), continuing its own conversation")
	d.Wait("one agent row", Timeout, func() bool { return agentRowCount(d.Screen(pane)) == 1 })
	if got := strings.TrimSpace(d.Tmux("list-panes", "-s", "-t", "="+name, "-F", "#{pane_id} #{pane_pid}")); got != own {
		t.Errorf("the person's session %s has panes %q, want only their own %q", name, got, own)
	}
	if got := d.Screen(strings.Fields(own)[0]); got != ownScreen {
		t.Errorf("the person's pane changed:\nbefore %q\nafter  %q", ownScreen, got)
	}
	if _, _, ok := agentIn(d, name); ok {
		t.Errorf("an agent runs in %s", name)
	}
	noCopies(d, name+"-2")
	if n := agentRowCount(d.Screen(pane)); n != 1 {
		t.Errorf("%d agent rows, want 1:\n%s", n, d.Dump())
	}
}
