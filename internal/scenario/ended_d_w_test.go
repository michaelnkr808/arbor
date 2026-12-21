package scenario

import (
	"strings"
	"testing"
	"time"
)

func deleteEnded(d *Desk, pane, name string) string {
	d.T.Helper()
	act(d, pane, name, "d", "d's question", func(s string) bool {
		return strings.HasPrefix(bottomLine(s), "Delete "+name+"? y/n")
	})
	d.Keys(pane, "y")
	var s string
	d.Wait("d to delete "+name, Timeout, func() bool {
		s = d.Screen(pane)
		return strings.Contains(bottomLines(s), "Deleted "+name+".")
	})
	return bottomLines(s)
}

func rowStaysGone(d *Desk, pane, name string) {
	d.T.Helper()
	d.Wait("the row of "+name+" to go", Timeout, func() bool { return rowOf(d.Screen(pane), name) == "" })
	for i := 0; i < 20; i++ {
		time.Sleep(250 * time.Millisecond)
		if row := rowOf(d.Screen(pane), name); row != "" {
			d.T.Fatalf("the row of %s came back: %q\n%s", name, row, d.Dump())
		}
	}
}

func TestDOnAnEndedAgentWithItsPaneOpenClosesThePaneAndForgetsIt(t *testing.T) {
	d, pane, name, _, deadPane := endAgentKeepingPane(t)
	said := deleteEnded(d, pane, name)
	if !strings.Contains(said, "pane was closed") {
		t.Fatalf("d's answer does not say the pane was closed: %q", said)
	}
	if paneListed(d, deadPane) {
		t.Fatalf("the ended pane %s is still open\n%s", deadPane, d.Dump())
	}
	rowStaysGone(d, pane, name)
	if _, _, ok := agentIn(d, name); ok {
		t.Fatalf("an agent runs in %s after d\n%s", name, d.Dump())
	}
}

func TestDOnAnEndedAgentWithoutProofForgetsItAndLeavesThePane(t *testing.T) {
	d, pane, name, _, deadPane := endAgentKeepingPane(t)
	d.Tmux("set-option", "-p", "-t", deadPane, "@arbor-pid", "1|/nowhere|not-the-agent")
	said := deleteEnded(d, pane, name)
	if !strings.Contains(said, "not closed") || !strings.Contains(said, "left as it is") {
		t.Fatalf("d's answer does not say the pane was left: %q", said)
	}
	if !strings.Contains(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_id} #{pane_dead}"), deadPane+" 1") {
		t.Fatalf("the ended pane %s was touched\n%s", deadPane, d.Dump())
	}
	rowStaysGone(d, pane, name)
}

func TestWOnAnEndedAgentWithItsPaneOpenStartsItAgainAsRDoes(t *testing.T) {
	d, pane, name, old, deadPane := endAgentKeepingPane(t)
	act(d, pane, name, "w", "w to start "+name+" again", func(s string) bool {
		return strings.Contains(bottomLine(s), "Restored "+name)
	})
	d.Wait(name+" to run again in a new process", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		return ok && a.PID != old.PID
	})
	if paneListed(d, deadPane) {
		t.Fatalf("the ended pane %s is still open\n%s", deadPane, d.Dump())
	}
	waitRow(d, pane, name, "idle")
}
