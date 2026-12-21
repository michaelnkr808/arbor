package scenario

import (
	"strings"
	"syscall"
	"testing"
)

func TestREndedAgentWithOnlyThePersonsShellLeftStartsItAsASecondSession(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	old, _, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("no agent runs in %s\n%s", name, d.Dump())
	}
	shell := strings.TrimSpace(d.Tmux("split-window", "-d", "-t", "="+name+":", "-P", "-F", "#{pane_id} #{pane_pid}"))
	shellPane, shellPID, _ := strings.Cut(shell, " ")
	if err := syscall.Kill(old.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.Wait("the agent's pane to close and leave the shell", Timeout, func() bool {
		return strings.TrimSpace(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_id}")) == shellPane
	})
	waitRow(d, pane, name, "done")
	act(d, pane, name, "R", "R to start "+name+" again", func(s string) bool {
		return strings.Contains(bottomLines(s), "Restored "+name) && strings.Contains(bottomLines(s), "It runs as "+name+"-2")
	})
	d.Wait(name+" to run again as "+name+"-2", Timeout, func() bool {
		_, _, ok := agentIn(d, name+"-2")
		return ok
	})
	if got := strings.TrimSpace(d.Tmux("list-panes", "-t", "="+name+":", "-F", "#{pane_id} #{pane_pid}")); got != shell {
		t.Fatalf("the person's shell in %s changed: %q, was %q\n%s", name, got, shell, d.Dump())
	}
	if _, _, ok := agentIn(d, name); ok {
		t.Fatalf("an agent runs in the person's session %s\n%s", name, d.Dump())
	}
	if got := strings.TrimSpace(d.Tmux("display-message", "-p", "-t", shellPane, "#{pane_pid}")); got != shellPID {
		t.Fatalf("the person's shell was replaced: process %s, was %s", got, shellPID)
	}
	if shown := d.Tmux("capture-pane", "-p", "-t", shellPane); strings.Contains(shown, "resume") || strings.Contains(shown, "claude") {
		t.Fatalf("something was typed into the person's shell:\n%s", shown)
	}
	last := ""
	d.Wait("one row for "+name+", idle", Timeout, func() bool {
		last = listRows(d.Screen(pane))
		return strings.Count(last, name) == 1 && rowSaysAfterMark(last, name, "idle")
	})
}
