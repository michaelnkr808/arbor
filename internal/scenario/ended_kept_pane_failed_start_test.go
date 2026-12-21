package scenario

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAStartThatDiesAtOnceAfterROnAKeptDeadPaneKeepsOneRowThatRetries(t *testing.T) {
	d, pane, name, old, _ := endAgentKeepingPane(t)
	d.SlowToList()
	d.Tmux("set-option", "-g", "remain-on-exit", "on")
	selectRow(d, pane, name)
	d.Keys(pane, "R")
	var second Agent
	deadline := time.Now().Add(Timeout)
	for {
		a, _, ok := agentIn(d, name)
		if ok && a.PID != old.PID {
			second = a
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no agent started again in %s\n%s", name, d.Dump())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(second.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.Wait(name+" to read as ended on one row", Timeout, func() bool {
		rows := listRows(d.Screen(pane))
		return strings.Count(rows, name) == 1 && strings.Contains(rows, name+" ✻ done")
	})
	selectRow(d, pane, name)
	d.Keys(pane, "R")
	d.Wait("R to start "+name+" again", Timeout, func() bool {
		if strings.Contains(bottomLines(d.Screen(pane)), "Restore 1 agent?") {
			d.Keys(pane, "y")
		}
		a, _, ok := agentIn(d, name)
		return ok && a.PID != second.PID
	})
}
