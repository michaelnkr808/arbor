package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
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
	waitRow(d, pane, a, "stopped")
	waitRow(d, pane, b, "stopped")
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
	waitRow(d, one, a, "stopped")
	waitRow(d, two, a, "stopped")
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
		first := strings.SplitN(s, "\n", 2)[0]
		return strings.Contains(first, "╭ welcome") || strings.Contains(first, "╭ catch-up")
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

// recordsOf reads the agent records of every project in the desk's Arbor
// home that hold tmux session name (live, paused or stopped by a restart;
// not ended).
func recordsOf(d *Desk, name string) []map[string]any {
	d.T.Helper()
	files, _ := filepath.Glob(filepath.Join(d.ArborHome, "projects", "*", "session.json"))
	var out []map[string]any
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s struct {
			Nodes map[string]map[string]any `json:"nodes"`
		}
		if json.Unmarshal(data, &s) != nil {
			continue
		}
		for _, n := range s.Nodes {
			if n["tmux_session"] == name && n["status"] != "killed" {
				out = append(out, n)
			}
		}
	}
	return out
}

// waitRecordConversation waits until name has exactly one record and it
// says conversation conv.
func waitRecordConversation(d *Desk, name, conv string) {
	d.T.Helper()
	d.Wait("one record of "+name+" in conversation "+conv, Timeout, func() bool {
		recs := recordsOf(d, name)
		return len(recs) == 1 && recs[0]["resume_id"] == conv
	})
}

// :close gives the new conversation an id of Arbor's own (--session-id), so
// the record knows it before any look at the agents lists it. A reboot right
// after the close, before anyone spoke to the agent, still leaves its restart
// row; R starts it fresh (there is nothing to continue) under a NEW id it
// gives and records, never the one given before, and the record stays one
// record, in that new conversation.
func TestClosedAgentGetsARestartRowAfterAReboot(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	fresh := waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name)
	if !strings.Contains(d.Calls(), "--session-id "+fresh.SessionID) {
		t.Fatalf("the new conversation %s was not given its id by Arbor:\n%s", fresh.SessionID, d.Calls())
	}
	waitRecordConversation(d, name, fresh.SessionID)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "stopped")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	again := waitNewConversation(d, name, fresh) // no transcript: fresh, under a new id
	waitRow(d, pane, name, "idle")
	if n := strings.Count(d.Calls(), "--session-id "+fresh.SessionID); n != 1 {
		t.Errorf("--session-id %s given %d times, want once (the close only)\n%s", fresh.SessionID, n, d.Calls())
	}
	if !strings.Contains(d.Calls(), "--session-id "+again.SessionID) {
		t.Errorf("R's fresh start was not given its id %s by Arbor:\n%s", again.SessionID, d.Calls())
	}
	if strings.Contains(d.Calls(), "--resume "+fresh.SessionID) {
		t.Errorf("R tried to resume a conversation with no transcript:\n%s", d.Calls())
	}
	waitRecordConversation(d, name, again.SessionID)
	noCopies(d, name)
	d.WaitScreen(pane, "the list to show "+name+" once", func(s string) bool { return strings.Count(s, " "+name+" ") == 1 })
}

// R after a reboot of an agent never spoken to starts it fresh. A Claude Code
// whose help does not list --session-id is not given it (Arbor reads the help
// once per run): the agent starts as before, its id comes with the next look
// at the agents, and the daily log says so once.
func TestRestoreFreshWithAClaudeThatHasNoSessionIDFlag(t *testing.T) {
	d, pane := open(t)
	name := startAgent(d, pane)
	waitRow(d, pane, name, "idle")
	reboot(d)
	d.NoSessionIDFlag()
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "stopped")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	waitRow(d, pane, name, "idle")
	a, _, ok := agentIn(d, name)
	if !ok {
		t.Fatalf("%s is not running after R:\n%s", name, d.Dump())
	}
	waitRecordConversation(d, name, a.SessionID)
	if strings.Contains(d.Calls(), "--session-id") {
		t.Errorf("a claude whose help has no --session-id was given it:\n%s", d.Calls())
	}
	waitDailyLog(d, "does not list --session-id")
	noCopies(d, name)
}

// waitDailyLog waits until today's daily log holds text.
func waitDailyLog(d *Desk, text string) {
	d.T.Helper()
	path := filepath.Join(d.ArborHome, "log", time.Now().Format("2006-01-02")+".md")
	d.Wait("the daily log to say "+text, Timeout, func() bool {
		data, _ := os.ReadFile(path)
		return strings.Contains(string(data), text)
	})
}

// A closed agent that was spoken to before the reboot has a transcript under
// the id Arbor gave it: R resumes that conversation, it does not start a
// blank one.
func TestClosedAgentSpokenToBeforeARebootResumes(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	fresh := waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name)
	waitRow(d, pane, name, "idle")
	reply(d, pane, name, "after the close for "+name)
	waitRecordConversation(d, name, fresh.SessionID)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "stopped")
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	waitSameConversation(d, name, fresh)
	waitRow(d, pane, name, "idle")
	if !strings.Contains(d.Calls(), "--resume "+fresh.SessionID) {
		t.Errorf("R did not resume the conversation %s:\n%s", fresh.SessionID, d.Calls())
	}
	if data, _ := os.ReadFile(transcriptOf(d, fresh)); !strings.Contains(string(data), "after the close for "+name) {
		t.Errorf("the resumed conversation lost what was said to it:\n%s", data)
	}
	noCopies(d, name)
}

// :close with a Claude Code whose help does not list --session-id: Arbor
// does not give it (it read the help once, at the first start that would),
// and the close goes as it did before Arbor gave ids: the new conversation
// starts, and the record takes its id from the next look at the agents.
func TestCloseWithAClaudeThatHasNoSessionIDFlag(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	d.NoSessionIDFlag()
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	fresh := waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name+": it starts again as a new conversation")
	waitRecordConversation(d, name, fresh.SessionID)
	if strings.Contains(d.Calls(), "--session-id") {
		t.Errorf("a claude whose help has no --session-id was given it:\n%s", d.Calls())
	}
	if !strings.Contains(d.Calls(), "--help") {
		t.Errorf("Arbor did not read claude's help:\n%s", d.Calls())
	}
	waitDailyLog(d, "does not list --session-id")
	waitRow(d, pane, name, "idle")
	noCopies(d, name)
}

// A person who quits the new conversation within the first second after
// "Closed" (/exit) sees a true line, the same as for a claude that could not
// start: it ended right after it started. Nothing claims a cause, and no row
// is promised: the agent, seen running before the close, ends as any agent
// one quits, one record at most and no copy.
func TestExitRightAfterACloseSaysOnlyWhatIsTrue(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	fresh := waitNewConversation(d, name, old)
	_, p, _ := agentIn(d, name)
	d.WaitText(pane, "Closed "+name)
	d.Type(p.ID, "/exit")
	d.Keys(p.ID, "Enter")
	d.WaitText(pane, "Closed "+name+", but its new conversation ended right after it started")
	if !strings.Contains(d.Calls(), "--session-id "+fresh.SessionID) {
		t.Fatalf("the new conversation %s was not given its id by Arbor:\n%s", fresh.SessionID, d.Calls())
	}
	d.Wait(name+"'s row to go", Timeout, func() bool { return len(recordsOf(d, name)) == 0 })
	if s := d.Screen(pane); strings.Contains(s, "its row stays") || strings.Contains(s, "did not start") {
		t.Errorf("the notice claims more than is true:\n%s", s)
	}
	if _, _, ok := agentIn(d, name); ok {
		t.Errorf("%s runs again after its /exit:\n%s", name, d.Dump())
	}
}

// The same /exit right after "Closed" with a second Arbor window open ends
// the agent the same way: the other window saw it running before the close
// as this one did, so it does not take the new conversation's quick end for
// a restart's. No window shows a restart row, and no record is left stopped.
func TestExitRightAfterACloseEndsAlikeWithTwoWindows(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	two := d.StartArborWindow("main")
	toList(d, two)
	waitRow(d, two, name, "idle")
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	waitNewConversation(d, name, old)
	_, p, _ := agentIn(d, name)
	d.WaitText(pane, "Closed "+name)
	d.Type(p.ID, "/exit")
	d.Keys(p.ID, "Enter")
	d.WaitText(pane, "Closed "+name+", but its new conversation ended right after it started")
	d.Wait(name+"'s record to end", Timeout, func() bool { return len(recordsOf(d, name)) == 0 })
	// Long enough for both windows' polls to decide it (about 6 s did it).
	deadline := time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		if recs := recordsOf(d, name); len(recs) != 0 {
			t.Fatalf("a record of %s came back: %v\n%s", name, recs, d.Dump())
		}
		for _, w := range []string{pane, two} {
			if s := d.Screen(w); strings.Contains(s, "its row stays") || rowSays(s, name, "stopped") {
				t.Fatalf("a window shows %s as a restart row:\n%s", name, d.Dump())
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	// Recent lists it at most once (the folded line counts its agents).
	for _, w := range []string{pane, two} {
		if m := regexp.MustCompile(`recent · [a-z]+ · ([0-9]+)`).FindStringSubmatch(d.Screen(w)); m != nil && m[1] != "1" {
			t.Errorf("Recent: %v\n%s", m, d.Screen(w))
		}
	}
}

// rowSays reports whether a list line of the screen names name and ends in
// state.
func rowSays(screen, name, state string) bool {
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, " "+name+" ") && strings.HasSuffix(strings.TrimRight(strings.TrimRight(l, " "), "│ "), state) {
			return true
		}
	}
	return false
}

// A closed agent never spoken to, its new conversation started with the id
// Arbor gave it: Arbor quit and opened again knows the running agent as its
// own (the id last on its command line is Arbor's), listed once, idle.
func TestClosedAgentIsArborsOwnAfterAQuitAndReopen(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	fresh := waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name)
	waitRecordConversation(d, name, fresh.SessionID)
	d.Keys(pane, "q")
	d.Wait("Arbor to quit", Timeout, func() bool { return !d.HasSession("main") })
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "idle")
	if a, _, ok := agentIn(d, name); !ok || a.PID != fresh.PID {
		t.Errorf("the agent did not keep running through the quit: %+v", a)
	}
	d.WaitScreen(pane, "the list to show "+name+" once", func(s string) bool { return strings.Count(s, " "+name+" ") == 1 })
	waitRecordConversation(d, name, fresh.SessionID)
	noCopies(d, name)
}

// q once the close's new claude runs (the close may still say it starts the
// agent again as a new conversation): Arbor opened again has one record of the agent,
// on the new conversation, and one row; no paused row whose w would start a
// second copy on the old conversation.
func TestQuitWhileTheCloseStartsTheNewConversation(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	// The new claude runs: its start has returned, and Arbor may still be
	// looking at it.
	fresh := waitNewConversation(d, name, old)
	d.Keys(pane, "q")
	d.Wait("Arbor to quit or ask", Timeout, func() bool {
		if !d.HasSession("main") {
			return true
		}
		s := d.Screen(pane)
		return strings.Contains(s, "Quit anyway? y/n") || strings.Contains(s, "No close is under way any more. Quit? y/n")
	})
	if d.HasSession("main") {
		t.Logf("q asked: %s", d.Screen(pane))
		d.Keys(pane, "y")
	}
	d.Wait("Arbor to quit", Timeout, func() bool { return !d.HasSession("main") })
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "idle")
	waitRecordConversation(d, name, fresh.SessionID)
	d.WaitScreen(pane, "the list to show "+name+" once", func(s string) bool { return strings.Count(s, " "+name+" ") == 1 })
	if recs := recordsOf(d, name); len(recs) != 1 || recs[0]["paused"] == true {
		t.Errorf("records of %s after the reopen: %v", name, recs)
	}
	noCopies(d, name)
}
