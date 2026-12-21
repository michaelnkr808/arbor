package scenario

import (
	"strings"
	"testing"
)

func TestAnAdoptedAgentPausedAndResumedKeepsItsNameBesideOthers(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "exp", "-c", d.Project)
	b := startNamedAs(d, pane, "exp", "exp-2")
	reply(d, pane, b, "first message for exp-2")
	d.Tmux("kill-session", "-t", "=exp")
	pauseNamed(d, pane, b)

	d.Tmux("new-session", "-d", "-s", "exp", "-c", d.Project, "--", "claude", "--name", "exp")
	waitRow(d, pane, "exp", "idle")
	reply(d, pane, "exp", "first message for exp")
	oldH, _, _ := agentIn(d, "exp")
	selectRow(d, pane, "exp")
	d.Keys(pane, "w")
	confirm(d, pane, "stop it?")
	d.Wait("the hand-run exp to stop", Timeout, func() bool { _, _, ok := agentIn(d, "exp"); return !ok })
	waitRow(d, pane, "exp", "paused")

	selectRow(d, pane, b)
	d.Keys(pane, "w")
	d.Wait(b+" to run again", Timeout, func() bool { _, _, ok := agentIn(d, b); return ok })
	waitRow(d, pane, b, "idle")
	if d.HasSession("exp") {
		t.Errorf("a session exp exists while the paused exp keeps the name\n%s", d.Dump())
	}

	startNamedAs(d, pane, "exp", "exp-3")

	selectRow(d, pane, "exp")
	d.Keys(pane, "w")
	waitSameConversation(d, "exp", oldH)
	waitRow(d, pane, "exp", "idle")
	for _, s := range []string{"exp", "exp-2", "exp-3"} {
		if !d.HasSession(s) {
			t.Errorf("no session %s\n%s", s, d.Dump())
		}
	}
	if rows := rowsOf(d.Screen(pane), "exp"); len(rows) != 1 {
		t.Errorf("rows named exp: %q\n%s", rows, d.Dump())
	}
	if rows := rowsOf(d.Screen(pane), "exp-2"); len(rows) != 1 {
		t.Errorf("rows named exp-2: %q\n%s", rows, d.Dump())
	}
}

func TestAPausedAdoptedAgentWhoseSessionIsStillThereComesBackBesideItAndTheScreenSaysSo(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "work", "-c", d.Project)
	shellPane := d.Tmux("display-message", "-p", "-t", "=work:", "#{pane_id}")
	d.Tmux("send-keys", "-t", strings.TrimSpace(shellPane), "-l", "claude --name work")
	d.Tmux("send-keys", "-t", strings.TrimSpace(shellPane), "Enter")
	waitRow(d, pane, "work", "idle")
	reply(d, pane, "work", "first message for work")
	selectRow(d, pane, "work")
	d.Keys(pane, "w")
	confirm(d, pane, "stop it?")
	d.Wait("the hand-run claude to stop", Timeout, func() bool { _, _, ok := agentIn(d, "work"); return !ok })
	waitRow(d, pane, "work", "paused")
	if !d.HasSession("work") {
		t.Fatalf("w closed the session of the person's terminal\n%s", d.Dump())
	}

	selectRow(d, pane, "work")
	d.Keys(pane, "w")
	d.Wait("the agent to run again in work-2", Timeout, func() bool { _, _, ok := agentIn(d, "work-2"); return ok })
	waitRow(d, pane, "work", "idle")
	d.WaitText(pane, "work is still open, and Arbor leaves it alone")
	if !d.HasSession("work") {
		t.Errorf("the person's session work is gone\n%s", d.Dump())
	}
	for _, p := range d.Panes() {
		if p.Session == "work" && p.ID != strings.TrimSpace(shellPane) {
			t.Errorf("a pane of Arbor's start in the person's session: %+v", p)
		}
	}
	if rows := rowsOf(d.Screen(pane), "work"); len(rows) != 1 {
		t.Errorf("rows named work: %q, want the agent's one\n%s", rows, d.Dump())
	}
}
