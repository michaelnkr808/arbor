package scenario

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAStartThatDiesAtOnceAfterRKeepsOneRowThatRetries(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	old, _, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent runs in %s\n%s", name, d.Dump())
	}
	shell := strings.TrimSpace(d.Tmux("split-window", "-d", "-t", "="+name+":", "-P", "-F", "#{pane_id} #{pane_pid}"))
	shellPane, _, _ := strings.Cut(shell, " ")
	if err := syscall.Kill(old.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.Wait("the agent's pane to close and leave the shell", Timeout, func() bool {
		return strings.TrimSpace(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_id}")) == shellPane
	})
	waitRow(d, pane, name, "done")
	d.SlowToList()
	selectRow(d, pane, name)
	d.Keys(pane, "R")
	var second Agent
	deadline := time.Now().Add(Timeout)
	for {
		a, _, ok := agentIn(d, name+"-2")
		if ok {
			second = a
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no agent started as %s-2\n%s", name, d.Dump())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(second.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.Wait(name+"-2 to show as starting", Timeout, func() bool {
		return strings.Contains(listRows(d.Screen(pane)), name+"-2")
	})
	d.Wait(name+" to read as stopped by a restart", Timeout, func() bool {
		rows := listRows(d.Screen(pane))
		return !strings.Contains(rows, name+"-2") && rowSaysAfterMark(rows, name, "stopped")
	})
	for i := 0; i < 20; i++ {
		time.Sleep(250 * time.Millisecond)
		if rows := listRows(d.Screen(pane)); strings.Count(rows, name) != 1 || !rowSaysAfterMark(rows, name, "stopped") {
			t.Fatalf("the list shows %q, want one stopped row of %s\n%s", rows, name, d.Dump())
		}
	}
	act(d, pane, name, "R", "R on the stopped row to start "+name+" again", func(s string) bool {
		return strings.Contains(bottomLines(s), "Restor")
	})
}
