package scenario

import (
	"strings"
	"testing"
	"time"
)

// Three daily actions a user found broken before the fixes (from earlier notes).

// w right after a :restart pauses the agent: the restart started a new
// process, and Arbor knows it as its own at once (it used to say it had no
// record of the agent until the next poll).
func TestPauseRightAfterRestart(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
	d.WaitText(pane, "Restarted")
	selectRow(d, pane, name)
	d.Keys(pane, "w") // once, the instant the restart is done
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok && len(d.Agents()) == 0 })
	waitRow(d, pane, name, "paused")
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	waitSameConversation(d, name, old)
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}

// R pressed the instant Arbor is opened again after a reboot, before the
// rows say "restart": it says Arbor is still reading the agents and asks once
// it knows (it used to say no agent was stopped).
func TestRRightAfterReopening(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	d.Keys(pane, "R")
	d.WaitScreen(pane, "R's answer", func(s string) bool {
		return strings.Contains(s, "still reading") || strings.Contains(s, "y/n") || strings.Contains(s, "No agent was stopped")
	})
	if s := d.Screen(pane); strings.Contains(s, "No agent was stopped") {
		t.Fatalf("R right after reopening said no agent was stopped\n%s", d.Dump())
	}
	// The question comes up by itself, once the agents are read: Arbor holds
	// the first key after it (read it first), so y is pressed again, as the
	// owner would.
	d.WaitText(pane, "Restore 1 agent? y/n")
	for try := 0; strings.Contains(d.Screen(pane), "Restore 1 agent? y/n"); try++ {
		if try == 10 {
			t.Fatalf("y did not answer R's question\n%s", d.Dump())
		}
		d.Keys(pane, "y")
		d.Wait("y to be taken or held", Timeout, func() bool {
			s := d.Screen(pane)
			return !strings.Contains(s, "Restore 1 agent? y/n") || strings.Contains(s, "not taken")
		})
		time.Sleep(time.Second)
	}
	waitSameConversation(d, name, old)
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}

// startInFolder starts an agent with c in the project folder itself (^F on
// the name question), with flags typed on the Command line, and returns its
// name once it runs.
func startInFolder(d *Desk, pane, flags string) string {
	d.T.Helper()
	before := len(d.Agents())
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "j", "the More line", func(s string) bool { return strings.Contains(s, "More") })
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Command", "claude")
	d.Keys(pane, "j", "j", "j", "j", "j")
	d.Press(pane, "Enter", "the extra flags box", func(s string) bool { return strings.Contains(s, "Extra flags for claude") })
	d.Type(pane, flags)
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "the flags on the Command line", func(s string) bool {
		return strings.Contains(s, flags) && !strings.Contains(s, "Extra flags for claude")
	})
	s := d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	name := nameLine.FindStringSubmatch(s)[1]
	d.Keys(pane, "C-f")
	d.Wait("agent "+name+" to run", Timeout, func() bool { return len(d.Agents()) > before && d.HasSession(name) })
	waitRow(d, pane, name, "idle")
	return name
}

// w pauses an agent working in the project folder (no worktree of its own):
// its process stops, nothing is committed, its row says paused. w again
// resumes the same conversation in the same folder, with its flags (it used
// to refuse: "Only an agent with its own worktree can do that").
func TestPauseAndResumeAnAgentInTheProjectFolder(t *testing.T) {
	d, pane := open(t)
	name := startInFolder(d, pane, scenarioFlags)
	waitFlagCalls(d, "the start", 1)
	reply(d, pane, name, "first message for "+name)
	old, _, _ := agentIn(d, name)
	if old.Cwd != d.Project {
		t.Fatalf("%s works in %s, not the project folder %s", name, old.Cwd, d.Project)
	}
	head := d.Git(d.Project, "rev-parse", "HEAD")

	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	// Regression: the row says paused the moment the pause is done,
	// not "idle" until the next poll.
	s := d.WaitText(pane, "Paused "+name)
	if rows := rowsOf(s, name); len(rows) != 1 || !strings.Contains(rows[0], "paused") {
		t.Errorf("right after the pause the list shows %q, want one paused row", rows)
	}
	d.Wait(name+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok && len(d.Agents()) == 0 })
	waitRow(d, pane, name, "paused")
	if got := d.Git(d.Project, "rev-parse", "HEAD"); got != head {
		t.Errorf("the pause committed in the project folder: %s, was %s", got, head)
	}
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	waitSameConversation(d, name, old)
	waitFlagCalls(d, "after pause and resume", 2)
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}

// An R that waits is dropped by Esc: once the agents are read no question
// comes up under the owner's hands. (Moving to Home or
// another project without Esc only says to press R again; agentops tests it.)
func TestAWaitingRIsDroppedByEsc(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	d.Keys(pane, "R")
	d.WaitText(pane, "still reading")
	d.Keys(pane, "Escape") // on the list Esc also opens Home
	d.WaitScreen(pane, "Esc's Home", onHome)
	d.WaitText(pane, "1 agent stopped by a restart") // read now (Home counts it)
	d.Keys(pane, "Escape")
	d.WaitScreen(pane, "the list again", onList)
	waitRow(d, pane, name, "restart")
	time.Sleep(4 * time.Second) // a poll or two more: still no question
	if s := d.Screen(pane); strings.Contains(s, "y/n") {
		t.Fatalf("a dropped R asked anyway\n%s", d.Dump())
	}
	if len(d.Agents()) != 0 {
		t.Errorf("a dropped R restored something: %+v", d.Agents())
	}
}

// rowsOf is every list line of the agent name.
func rowsOf(screen, name string) []string {
	var out []string
	for _, l := range strings.Split(screen, "\n") {
		left, _, _ := strings.Cut(l, "││")
		if strings.HasPrefix(strings.TrimSpace(left), "│") && strings.Contains(left, " "+name+" ") {
			out = append(out, strings.TrimSpace(left))
		}
	}
	return out
}

// Regression: R waits, then the start box (c) is open when
// the agents are read. No question opens under the box; once it is closed the
// bottom line says what to do (R again), and R then asks.
func TestAWaitingRWithTheStartBoxOpenSaysPressRAgain(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	d.Keys(pane, "R")
	d.WaitText(pane, "still reading")
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	time.Sleep(12 * time.Second) // three polls and more: the agents are read while the box is open
	if s := d.Screen(pane); strings.Contains(s, "y/n") {
		t.Fatalf("R's question opened under the start box\n%s", d.Dump())
	}
	d.Keys(pane, "Escape")
	s := d.WaitScreen(pane, "the box closed, with a word about R", func(s string) bool {
		return !strings.Contains(s, "Start an agent") &&
			(strings.Contains(s, "press R again") || strings.Contains(s, "R stopped waiting") || strings.Contains(s, "R restores"))
	})
	if strings.Contains(s, "y/n") {
		t.Fatalf("a question opened after the box closed\n%s", d.Dump())
	}
	if !onList(s) {
		d.Keys(pane, "Escape")
		d.WaitScreen(pane, "the list", onList)
	}
	d.Keys(pane, "R")
	d.WaitText(pane, "Restore 1 agent? y/n")
	for try := 0; strings.Contains(d.Screen(pane), "Restore 1 agent? y/n"); try++ {
		if try == 10 {
			t.Fatalf("y did not answer R's question\n%s", d.Dump())
		}
		d.Keys(pane, "y")
		time.Sleep(time.Second)
	}
	waitSameConversation(d, name, old)
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}

// Regression: R waits, then Tab opens the inbox. The question
// does not come up there; back on the list the hint says R restores them.
func TestAWaitingRDoesNotAskInTheInbox(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	d.Keys(pane, "R")
	d.WaitText(pane, "still reading")
	before := d.Screen(pane)
	d.Keys(pane, "Tab")
	d.WaitScreen(pane, "the inbox", func(s string) bool {
		return s != before && !onList(s) || strings.Contains(strings.ToLower(s), "inbox") && s != before
	})
	time.Sleep(12 * time.Second) // the agents are read meanwhile
	if s := d.Screen(pane); strings.Contains(s, "y/n") {
		t.Fatalf("R's question came up in the inbox\n%s", d.Dump())
	}
	d.Keys(pane, "Tab")
	d.WaitScreen(pane, "the list", onList)
	waitRow(d, pane, name, "restart")
	d.WaitText(pane, "R restores")
	if strings.Contains(d.Screen(pane), "y/n") {
		t.Fatalf("R's question came up after the inbox\n%s", d.Dump())
	}
}

// Regression: w resumed a paused agent in the
// project folder inside a shell window the owner had opened in the agent's
// tmux session, killing that shell. A resume never takes over a pane Arbor
// did not start: the agent comes back in a session of its own, the owner's
// shell runs on untouched, and the row still shows the agent's own name.
func TestResumeNeverTakesTheOwnersShellInTheAgentsSession(t *testing.T) {
	d, pane := open(t)
	name := startInFolder(d, pane, "--verbose")
	reply(d, pane, name, "first message for "+name)
	old, _, _ := agentIn(d, name)
	shell := d.Tmux("new-window", "-d", "-P", "-F", "#{pane_id}", "-t", "="+name+":", "-c", d.Project)
	shellPID := d.Tmux("display-message", "-p", "-t", shell, "#{pane_pid}")

	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { return len(d.Agents()) == 0 })
	waitRow(d, pane, name, "paused")
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	d.WaitText(pane, "Resumed "+name)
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
	if got, err := d.TmuxErr("display-message", "-p", "-t", shell, "#{pane_pid}"); err != nil || got != shellPID {
		t.Fatalf("the owner's shell pane %s was taken over or closed (pid %q, was %s; %v)\n%s", shell, got, shellPID, err, d.Dump())
	}
	if p, ok := d.PaneOf(back.PID); ok && p.ID == shell {
		t.Fatalf("the agent runs in the owner's shell pane %s", shell)
	}
	waitRow(d, pane, name, "idle") // its own name, not the session's (name-2)
	time.Sleep(4 * time.Second)    // a poll or two: no row for the owner's shell under the agent's old name
	s := d.Screen(pane)
	if strings.Contains(s, " "+name+"-2 ") {
		t.Errorf("the row shows the session's name %s-2, not the agent's\n%s", name, s)
	}
	if rows := rowsOf(s, name); len(rows) != 1 || !strings.Contains(rows[0], "idle") {
		t.Errorf("rows of %s: %q, want the one agent, idle (no row for the owner's shell)", name, rows)
	}
}
