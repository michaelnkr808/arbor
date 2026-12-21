package scenario

import (
	"fmt"
	"strings"
	"testing"
)

// Agents that keep an old list of Arbor's MCP servers (docs/reference/mcp.md,
// "Agents with an old list"): after the list changes, the running agents are
// marked on the agent list and named on the MCP tab, and R there restarts
// them after a y/n, with :restart's refusals. A busy agent is named with the
// reason and left alone.

const mcpProbeAndSecond = `{"version": 1, "servers": {
  "probe": {"all": true, "server": {"command": "/bin/echo", "env": {"PROBE_TOKEN": "s3cret"}}},
  "second": {"all": true, "server": {"type": "http", "url": "https://example.invalid/mcp"}}}}`

// agentListRow is the agent list's row of name: a line inside the list's box
// (the status bar names agents too, so rowOf can take it for the row).
func agentListRow(screen, name string) string {
	for _, l := range strings.Split(screen, "\n") {
		left, _, _ := strings.Cut(l, "││")
		if strings.HasPrefix(strings.TrimSpace(left), "│") && strings.Contains(left, " "+name+" ") {
			return left
		}
	}
	return ""
}

// waitMark waits until the list's row of name has the mark (want) or has not.
func waitMark(d *Desk, pane, name string, want bool) {
	d.T.Helper()
	d.Wait(fmt.Sprintf("the row of %s to have the old-list mark: %v", name, want), Timeout, func() bool {
		row := agentListRow(d.Screen(pane), name)
		return row != "" && strings.Contains(row, " "+name+" ↻") == want
	})
}

func TestMCPTabRestartsTheAgentsWithAnOldList(t *testing.T) {
	d, pane := open(t)
	writeMCPList(d, mcpProbe)
	idle, before := ready(d, pane)
	busy := startAgent(d, pane)
	first := waitStarts(d, "both starts", 2)
	if mcpServerNames(d, first) != "probe" {
		t.Fatalf("the busy agent's start got %q", first)
	}
	keepBusy(d, pane, busy)
	waitMark(d, pane, idle, false)

	// The list changes: both keep the old one, and both rows say so.
	writeMCPList(d, mcpProbeAndSecond)
	waitMark(d, pane, idle, true)
	waitMark(d, pane, busy, true)

	openMCPTab(d, pane)
	d.WaitText(pane, "2 agents have an old list")
	d.Keys(pane, "R")
	d.WaitText(pane, "Restart "+idle+"? y/n")
	d.WaitText(pane, busy+": working right now")
	answerY(d, pane)
	waitSameConversation(d, idle, before)
	next := waitStarts(d, "the restart", 3)
	if mcpServerNames(d, next) != "probe,second" {
		t.Fatalf("the restart got %q", next)
	}
	waitMark(d, pane, idle, false)
	waitMark(d, pane, busy, true)

	// The tab names only the busy one now.
	openMCPTab(d, pane)
	d.WaitText(pane, "1 agent has an old list: "+busy)

	noCopies(d, idle, busy)

	// A claude run by hand in a second pane of idle's session has no record
	// of its own. The restarted agent has one again: the next change marks
	// it, and not the one run by hand, which is never offered either.
	d.Keys(pane, "Escape")
	d.Tmux("split-window", "-d", "-t", "="+idle+":", "-c", d.Project, "--", "claude", "--name", "byhand")
	d.WaitScreen(pane, "the claude run by hand on the list", func(s string) bool { return agentListRow(s, "byhand") != "" })
	writeMCPList(d, mcpProbe) // busy still has this one: up to date again
	waitMark(d, pane, idle, true)
	waitMark(d, pane, busy, false)
	if row := agentListRow(d.Screen(pane), "byhand"); strings.Contains(row, "↻") {
		t.Fatalf("the claude run by hand is marked: %q", row)
	}
	openMCPTab(d, pane)
	d.WaitText(pane, "1 agent has an old list: "+idle)
	if s := d.Screen(pane); strings.Contains(s, "byhand") {
		t.Fatalf("the tab names the claude run by hand:\n%s", s)
	}
}

// The tester's steps for the must-fix: the question leaves a busy agent
// alone; it finishes its work while the question is open; y restarts only
// the agent the question named, and the other one keeps running untouched.
func TestMCPTabYNeverRestartsTheAgentTheQuestionLeftAlone(t *testing.T) {
	d, pane := open(t)
	writeMCPList(d, mcpProbe)
	idle, before := ready(d, pane)
	busy := startAgent(d, pane)
	waitStarts(d, "both starts", 2)
	_, release := keepBusy(d, pane, busy)
	writeMCPList(d, mcpProbeAndSecond)
	waitMark(d, pane, idle, true)
	waitMark(d, pane, busy, true)
	openMCPTab(d, pane)
	d.WaitText(pane, "2 agents have an old list")
	d.Keys(pane, "R")
	d.WaitText(pane, "Restart "+idle+"? y/n")
	d.WaitText(pane, busy+": working right now")
	busyBefore, _, _ := agentIn(d, busy)
	release()
	d.Wait(busy+" to finish its work", Timeout, func() bool {
		a, _, ok := agentIn(d, busy)
		return ok && a.Status == "idle"
	})
	answerY(d, pane)
	waitSameConversation(d, idle, before)
	waitStarts(d, "the restart", 3)
	// No wait on the clock for Arbor's poll: whether Arbor has seen busy
	// finish or not, y with busy in its plan shows. Seen idle, busy is
	// restarted (the pid and the start count below); still seen working, the
	// last line counts it as not restarted and names it. Only the agent the
	// question named is on the last line.
	end := ""
	for _, l := range strings.Split(d.WaitText(pane, "Restarted 1"), "\n") {
		if strings.Contains(l, "Restarted 1") {
			end = l
		}
	}
	if !strings.Contains(end, "Restarted 1 agent") || strings.Contains(end, busy) {
		t.Fatalf("the last line counts or names %s: %q", busy, end)
	}
	if a, _, ok := agentIn(d, busy); !ok || a.PID != busyBefore.PID {
		t.Fatalf("%s was restarted (pid %d, was %d)", busy, a.PID, busyBefore.PID)
	}
	if n := len(agentStarts(d)); n != 3 {
		t.Fatalf("%d starts, want 3:\n%s", n, strings.Join(agentStarts(d), "\n"))
	}

	// The open tab follows the agent list by itself: busy still keeps the
	// old list; when it ends, its row goes while the tab stays open, with no
	// change to the list and no reopen.
	openMCPTab(d, pane)
	d.WaitText(pane, "1 agent has an old list: "+busy)
	d.Tmux("kill-session", "-t", "="+busy)
	d.WaitScreen(pane, "the row about "+busy+" to go from the open tab", func(s string) bool {
		return strings.Contains(s, "‹ MCP ›") && !strings.Contains(s, "has an old list")
	})
}
