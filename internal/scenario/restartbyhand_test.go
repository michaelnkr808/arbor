package scenario

import (
	"strings"
	"testing"
)

func TestBareRestartLeavesAHandStartedClaudeAloneBesideArborsAgents(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	d.Tmux("new-session", "-d", "-s", "hand", "-c", d.Project, "--", "claude", "--name", "hd")
	waitRow(d, pane, "hd", "idle")
	tellAgent(d, "hand", "first message for hd")
	handOld, handPane, _ := agentIn(d, "hand")
	d.WaitText(handPane.ID, "ok: first message for hd")
	waitRow(d, pane, "hd", "idle")
	commandUntil(d, pane, "restart", "y/n")
	screen := d.Screen(pane)
	for _, want := range []string{"Restart 1 idle agent? y/n", "1 left out: started by hand", ":restart NAME takes it", name} {
		if !strings.Contains(screen, want) {
			t.Errorf("the question lacks %q:\n%s", want, screen)
		}
	}
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, old)
	d.WaitText(pane, "Restarted 1 agent")
	d.WaitText(pane, "1 left out: started by hand")
	now, _, ok := agentIn(d, "hand")
	if !ok || now.PID != handOld.PID {
		t.Errorf("the hand-started claude changed: before pid %d, now %+v (running %v)", handOld.PID, now, ok)
	}
}
