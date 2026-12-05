package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The flows that stop and start agents again: :close, :restart, w, the
// restart drill and R, quitting and reopening Arbor.

// ready starts an agent and gives it one message, so it has a conversation
// on disk that a restart can continue.
func ready(d *Desk, pane string) (string, Agent) {
	d.T.Helper()
	name := startAgent(d, pane)
	reply(d, pane, name, "first message for "+name)
	a, _, ok := agentIn(d, name)
	if !ok {
		d.T.Fatalf("no agent in session %s\n%s", name, d.Dump())
	}
	return name, a
}

// waitNewConversation waits until session name runs an agent in a new
// conversation (not old's) and returns it.
func waitNewConversation(d *Desk, name string, old Agent) Agent {
	d.T.Helper()
	var now Agent
	d.Wait(name+" to run a new conversation", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		now = a
		return ok && a.PID != old.PID && a.SessionID != old.SessionID
	})
	return now
}

// waitSameConversation waits until session name runs an agent in a new
// process that continues old's conversation, and returns it.
func waitSameConversation(d *Desk, name string, old Agent) Agent {
	d.T.Helper()
	var now Agent
	d.Wait(name+" to run again in its own conversation", Timeout, func() bool {
		a, _, ok := agentIn(d, name)
		now = a
		return ok && a.PID != old.PID && a.SessionID == old.SessionID
	})
	return now
}

// noCopies fails unless exactly one agent runs for each of names, in its own
// session, and no other agent runs at all (no session is a second copy of
// one of them, name-2 ...).
func noCopies(d *Desk, names ...string) {
	d.T.Helper()
	for _, s := range d.Sessions() {
		for _, n := range names {
			if strings.HasPrefix(s, n+"-") {
				d.T.Errorf("session %s is a second copy of %s\n%s", s, n, d.Dump())
			}
		}
	}
	agents := d.Agents()
	for _, n := range names {
		count := 0
		for _, a := range agents {
			for _, p := range d.Panes() {
				if p.Session == n && (a.PID == p.PID || childOf(a.PID, p.PID)) {
					count++
				}
			}
		}
		if count != 1 {
			d.T.Errorf("%d agents run in session %s, want 1\n%s", count, n, d.Dump())
		}
	}
	if len(agents) != len(names) {
		d.T.Errorf("%d agents run, want %d (%v)\n%s", len(agents), len(names), names, d.Dump())
	}
}

// closeAgent runs :close on the agent name and confirms it.
func closeAgent(d *Desk, pane, name string) {
	d.T.Helper()
	commandUntil(d, pane, "close", "Close "+name+"?")
	confirm(d, pane, "Close "+name+"?")
}

// :close on a plain agent types /close, waits for it, and starts the agent
// again as a new conversation under the same name.
func TestClosePlainAgent(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name)
	if data, _ := os.ReadFile(transcriptOf(d, old)); !strings.Contains(string(data), "/close") {
		t.Errorf("/close was not typed into the old conversation:\n%s", data)
	}
	noCopies(d, name)
}

// :close on an agent shown beside Arbor.
func TestCloseShownAgent(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	show(d, pane, name)
	closeAgent(d, pane, name)
	waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name)
	noCopies(d, name)
	// Nothing is left over: every pane is Arbor or an agent.
	d.Wait("no pane left over", Timeout, func() bool {
		for _, p := range d.Panes() {
			if p.Command != "arbor" && p.Command != "claude" {
				return false
			}
		}
		return true
	})
}

// :close on an agent a script runs below a shell (the pane respawned as a
// shell, then "sh launch.sh" runs claude without exec): a user's report.
func TestCloseWrappedAgent(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	_, p, _ := agentIn(d, name)
	launch := filepath.Join(d.Root, "launch.sh")
	if err := os.WriteFile(launch, []byte("claude --resume "+old.SessionID+" --name "+name+"\necho launch done\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// exec: tmux runs the command with sh -c, and a dash (Ubuntu's sh) left in
	// front would make the pane's own process sh, with bash as its child.
	d.Tmux("respawn-pane", "-k", "-t", p.ID, "exec bash --norc --noprofile -i")
	d.Wait("the shell in the pane", Timeout, func() bool {
		for _, q := range d.Panes() {
			if q.ID == p.ID && q.Command == "bash" {
				return true
			}
		}
		return false
	})
	d.WaitScreen(p.ID, "the shell's prompt", func(s string) bool { return strings.Contains(s, "$") })
	d.Type(p.ID, "sh "+launch)
	d.Keys(p.ID, "Enter")
	wrapped := waitSameConversation(d, name, old)
	waitRow(d, pane, name, "idle")
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	waitNewConversation(d, name, wrapped)
	d.WaitText(pane, "Closed "+name)
	noCopies(d, name)
}

// :restart stops the agent and starts it again in its own conversation.
func TestRestart(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	commandUntil(d, pane, "restart", "y/n")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, old)
	d.WaitText(pane, "Restarted")
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}

// w pauses an agent (its process stops, its row says paused) and w again
// resumes it in its own conversation.
func TestPauseAndResume(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, name); return !ok && len(d.Agents()) == 0 })
	waitRow(d, pane, name, "paused")
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	waitSameConversation(d, name, old)
	d.WaitText(pane, "Resumed "+name)
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}

// reboot stops everything the way a restart of the computer would: every
// agent and Arbor are killed outright and the tmux server goes away.
func reboot(d *Desk) {
	d.T.Helper()
	for _, p := range d.Panes() {
		_ = syscall.Kill(p.PID, syscall.SIGKILL)
	}
	for _, a := range d.Agents() {
		_ = syscall.Kill(a.PID, syscall.SIGKILL)
	}
	_, _ = d.TmuxErr("kill-server")
	d.Wait("everything to stop", Timeout, func() bool { return len(d.Agents()) == 0 && len(d.Panes()) == 0 })
	d.Arbor = ""
}

// The restart drill: two agents are killed as a reboot would kill them,
// Arbor is opened again, and R brings each back into its own conversation.
func TestRestartDrill(t *testing.T) {
	d, pane := open(t)
	a, oldA := ready(d, pane)
	b, oldB := ready(d, pane)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, a, "restart")
	waitRow(d, pane, b, "restart")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	waitSameConversation(d, a, oldA)
	waitSameConversation(d, b, oldB)
	waitRow(d, pane, a, "idle")
	waitRow(d, pane, b, "idle")
	noCopies(d, a, b)
}

// R with two Arbor windows open: each agent is restored once, not twice.
func TestRestoreWithTwoWindows(t *testing.T) {
	d, pane := open(t)
	a, oldA := ready(d, pane)
	b, oldB := ready(d, pane)
	reboot(d)
	one := d.StartArbor("main")
	two := d.StartArbor("second")
	toList(d, one)
	toList(d, two)
	waitRow(d, one, a, "restart")
	waitRow(d, two, a, "restart")
	d.Keys(one, "R")
	d.Keys(two, "R")
	confirm(d, one, "y/n")
	confirm(d, two, "y/n")
	waitSameConversation(d, a, oldA)
	waitSameConversation(d, b, oldB)
	waitRow(d, one, a, "idle")
	waitRow(d, two, b, "idle")
	// Both windows have finished their R; a late second restore would show
	// within a few of Arbor's polls, so the count is watched for a while.
	for _, w := range []string{one, two} {
		d.WaitScreen(w, "the end of its R", func(s string) bool { return !strings.Contains(s, "Restoring") })
	}
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if n := len(d.Agents()); n != 2 {
			t.Fatalf("%d agents run after R in two windows, want 2\n%s", n, d.Dump())
		}
	}
	noCopies(d, a, b)
	// Each conversation was resumed exactly once.
	for _, old := range []Agent{oldA, oldB} {
		if n := strings.Count(d.Calls(), "--resume "+old.SessionID); n != 1 {
			t.Errorf("conversation %s was resumed %d times, want once\n%s", old.SessionID, n, d.Calls())
		}
	}
}

// Quitting Arbor leaves the agents running; Arbor opened again lists each
// under its own name, once.
func TestQuitAndReopenKeepsNames(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	d.Keys(pane, "q")
	d.Wait("Arbor to quit", Timeout, func() bool { return !d.HasSession("main") })
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "idle")
	if a, _, ok := agentIn(d, name); !ok || a.PID != old.PID {
		t.Errorf("the agent did not keep running through the quit: %+v", a)
	}
	// Waited for, as a half-drawn list can show the row 0 times for a
	// moment; a row listed twice for good fails on the timeout.
	d.WaitScreen(pane, "the list to show "+name+" once", func(s string) bool { return strings.Count(s, " "+name+" ") == 1 })
}

// :close in window B of an agent shown beside window A: when the agent's
// pane goes, A draws its list beside the welcome again, and its bottom line
// no longer says how to go back to a list it already shows (it kept a
// full-width list and "back to the list" until Esc).
func TestCloseFromAnotherWindowOfAnAgentShownInTheFirst(t *testing.T) {
	d, one := open(t)
	name, old := ready(d, one)
	two := d.StartArbor("second")
	toList(d, two)
	show(d, one, name)
	waitRow(d, two, name, "idle")
	selectRow(d, two, name)
	closeAgent(d, two, name)
	waitNewConversation(d, name, old)
	d.WaitText(two, "Closed "+name)
	d.WaitScreen(one, "the list beside the welcome in the first window", func(s string) bool {
		return strings.Contains(strings.SplitN(s, "\n", 2)[0], "╭ welcome")
	})
	time.Sleep(time.Second) // a poll or two
	s := d.Screen(one)
	if lines := strings.Split(strings.TrimRight(s, "\n "), "\n"); strings.Contains(lines[len(lines)-1], "back to the list") {
		t.Errorf("the first window still says how to go back to the list:\n%s", s)
	}
	if len(d.WindowPanes(one)) != 1 {
		t.Errorf("the first window has %d panes, want Arbor's alone\n%s", len(d.WindowPanes(one)), d.Dump())
	}
	noCopies(d, name)
}
