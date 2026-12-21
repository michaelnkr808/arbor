package scenario

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestREndedAgentKeptDeadNextToThePersonsShellLeavesOneRow(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	d.Tmux("set-option", "-w", "-t", "="+name+":", "remain-on-exit", "on")
	old, _, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent runs in %s\n%s", name, d.Dump())
	}
	shell := strings.TrimSpace(d.Tmux("split-window", "-d", "-t", "="+name+":", "-P", "-F", "#{pane_id} #{pane_pid}"))
	shellPane, shellPID, _ := strings.Cut(shell, " ")
	if err := syscall.Kill(old.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.Wait("its pane to stay with its program ended", Timeout, func() bool {
		return strings.Contains(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_dead}"), "1")
	})
	waitRow(d, pane, name, "done")
	act(d, pane, name, "R", "R to start "+name+" again", func(s string) bool {
		return strings.Contains(bottomLines(s), "Restored "+name)
	})
	d.Wait(name+" to run again", Timeout, func() bool {
		_, _, ok := agentIn(d, name+"-2")
		return ok
	})
	if got := strings.TrimSpace(d.Tmux("display-message", "-p", "-t", shellPane, "#{pane_pid}")); got != shellPID {
		t.Fatalf("the person's shell was replaced: process %s, was %s", got, shellPID)
	}
	last := ""
	d.Wait("one row for "+name+", idle", Timeout, func() bool {
		last = listRows(d.Screen(pane))
		return strings.Count(last, name) == 1 && rowSaysAfterMark(last, name, "idle")
	})
	for i := 0; i < 20; i++ {
		time.Sleep(250 * time.Millisecond)
		if rows := listRows(d.Screen(pane)); strings.Count(rows, name) != 1 {
			t.Fatalf("the row of %s did not stay single: %s\n%s", name, rows, d.Dump())
		}
	}
}
