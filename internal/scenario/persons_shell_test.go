package scenario

import (
	"strings"
	"syscall"
	"testing"
)

func TestRNeverTakesThePersonsShellBesideAnAgentThatEndedByItself(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	shell := d.Tmux("split-window", "-d", "-P", "-F", "#{pane_id}", "-t", "="+name+":", "-c", old.Cwd)
	shellPID := d.Tmux("display-message", "-p", "-t", shell, "#{pane_pid}")
	d.Tmux("kill-pane", "-t", pane)
	d.Wait("Arbor to quit", Timeout, func() bool { return !d.HasSession("main") })
	if err := syscall.Kill(old.PID, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	d.Wait(name+" to end by itself", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok && len(d.Agents()) == 0 })

	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "stopped")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	var back Agent
	d.Wait("the agent back in its own conversation", Timeout, func() bool {
		for _, a := range d.Agents() {
			if a.SessionID == old.SessionID {
				back = a
				return true
			}
		}
		return false
	})
	if got, err := d.TmuxErr("display-message", "-p", "-t", shell, "#{pane_pid} #{pane_start_command}"); err != nil || strings.TrimSpace(got) != shellPID {
		t.Fatalf("the person's shell pane %s was taken over or closed (%q, was pid %s; %v)\n%s", shell, got, shellPID, err, d.Dump())
	}
	if p, ok := d.PaneOf(back.PID); ok && p.ID == shell {
		t.Fatalf("the agent runs in the person's shell pane %s", shell)
	}
}
