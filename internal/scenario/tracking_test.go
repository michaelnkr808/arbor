package scenario

import (
	"strings"
	"testing"
	"time"
)

// The named cases of docs/reference/agent-tracking.md, each recreated the way
// it was hit.

// watchFor fails the test when bad holds for pane's screen at any moment
// within d (the screen is read every 200 ms), and returns the last screen.
func watchFor(d *Desk, pane string, within time.Duration, what string, bad func(string) bool) string {
	d.T.Helper()
	var s string
	for end := time.Now().Add(within); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if s = d.Screen(pane); bad(s) {
			d.T.Fatalf("%s\n%s\n%s", what, s, d.Dump())
		}
	}
	return s
}

// The case "shown beside a second window": an agent window one started, shown beside a second Arbor window in
// the same tmux session. Window one listed it under the session's name
// ("main") and, 15 seconds later, drew a ghost "asks" row for the start it
// remembered, under "needs you". The agent keeps one row in window one, under
// its own name, never named after the shared session and never "asks".
func TestShownBesideASecondWindowInTheSameSession(t *testing.T) {
	d, one := open(t)
	name, _ := ready(d, one)
	two := d.StartArborWindow("main")
	toList(d, two)
	waitRow(d, two, name, "idle")
	show(d, two, name)
	// The ghost came once the start record was older than 15 s and the
	// listing still named another session: watch window one past that.
	watchFor(d, one, 25*time.Second, "window one shows a ghost row or a row named after the shared session", func(s string) bool {
		rows := rowsOf(s, name)
		if len(rowsOf(s, "main")) > 0 || len(rows) > 1 {
			return true
		}
		for _, r := range rows {
			if strings.Contains(r, "asks") || strings.Contains(r, "starting") {
				return true
			}
		}
		return false
	})
	if rows := rowsOf(d.Screen(one), name); len(rows) != 1 {
		t.Fatalf("window one shows %q for %s, want one row\n%s", rows, name, d.Dump())
	}
}

// The case "hand copy of a paused agent": a hand copy of a paused agent's conversation (claude --resume in a
// tmux session of its own). w on the hand copy's row answered as the paused
// agent ("Not resumed: ... that conversation is running right now"); it is
// the hand copy's row, an agent Arbor did not start. Not a repro: it passes
// on an earlier main (since fixed), so it is not skipped. It stays as
// a guard, so the tracking migration can't bring the bug back.
func TestWOnAHandCopyOfAPausedAgentIsTheHandCopys(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	d.Keys(pane, "w")
	confirm(d, pane, "Pause "+name+"?")
	d.Wait(name+" to stop", Timeout, func() bool { return len(d.Agents()) == 0 })
	waitRow(d, pane, name, "paused")
	d.Tmux("new-session", "-d", "-s", "plain", "-c", d.Project, "--", "claude", "--resume", old.SessionID)
	waitRow(d, pane, "plain", "idle")
	s := act(d, pane, "plain", "w", "w's answer on the hand copy's row", func(s string) bool {
		return strings.Contains(s, "stop it?") || strings.Contains(s, "Not resumed") || strings.Contains(s, "Resum") ||
			strings.Contains(s, "Pause ") || strings.Contains(s, "Arbor didn't start")
	})
	if !strings.Contains(s, "started outside Arbor; stop it?") {
		t.Fatalf("w on the hand copy's row did not ask to stop the hand copy\n%s", d.Dump())
	}
}

// The case "close right after restart": :close right after :restart of an agent started by hand said "Arbor
// can't read that session's card any more": the list still held the old
// process's outside record until the next poll. Until that poll reads the
// agent Arbor just started again, :close says so plainly (it may be working
// already: Codex); then it closes that agent.
func TestCloseRightAfterRestartingAHandStartedAgent(t *testing.T) {
	d, pane := open(t)
	d.Tmux("new-session", "-d", "-s", "side", "-c", d.Project, "--", "claude", "--name", "side")
	waitRow(d, pane, "side", "idle")
	reply(d, pane, "side", "first message for side")
	old, _, _ := agentIn(d, "side")
	selectRow(d, pane, "side")
	commandUntil(d, pane, "restart side", "y/n")
	confirm(d, pane, "y/n")
	d.WaitText(pane, "Restarted")
	waitSameConversation(d, "side", old)
	selectRow(d, pane, "side")
	command(d, pane, "close") // once, the instant the restart is done
	s := d.WaitScreen(pane, ":close's answer", func(s string) bool {
		return strings.Contains(s, "Close side?") || strings.Contains(s, "Not closed") || strings.Contains(s, "card any more") || strings.Contains(s, busyNote)
	})
	if strings.Contains(s, "card any more") {
		t.Fatalf(":close right after :restart could not read the card of the process the restart replaced\n%s", d.Dump())
	}
	for start := time.Now(); !strings.Contains(s, "Close side?"); {
		if !strings.Contains(s, "just restarted, try again in a moment") || time.Since(start) > Timeout {
			t.Fatalf(":close right after :restart neither asked nor said it was just restarted\n%s", d.Dump())
		}
		time.Sleep(time.Second)
		command(d, pane, "close")
		s = d.WaitScreen(pane, ":close's answer", func(s string) bool {
			return strings.Contains(s, "Close side?") || strings.Contains(s, "Not closed") || strings.Contains(s, busyNote)
		})
	}
	confirm(d, pane, "Close side?") // and it closes the agent the restart started, typing into its pane
	waitNewConversation(d, "side", old)
}

// The case "reply right after close": r right after :close went to the pane the close had just ended (the
// reply target was the last poll's pane). The reply reaches the agent :close
// started again.
func TestReplyRightAfterClose(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	d.WaitText(pane, "Closed "+name)
	fresh := waitNewConversation(d, name, old)
	selectRow(d, pane, name)
	d.Keys(pane, "r") // once, the instant the close is done
	s := d.WaitScreen(pane, "r's answer", func(s string) bool {
		return strings.Contains(s, "Reply to "+name) || strings.Contains(s, notMapped) || strings.Contains(s, "can't") || strings.Contains(s, "isn't")
	})
	if !strings.Contains(s, "Reply to "+name) {
		t.Fatalf("r right after :close did not open the reply box for the new agent\n%s", d.Dump())
	}
	d.Type(pane, "after close")
	d.WaitText(pane, "> after close")
	d.Keys(pane, "Enter")
	d.Wait("the agent :close started to answer", Timeout, func() bool {
		_, p, ok := agentIn(d, name)
		return ok && strings.Contains(d.Screen(p.ID), "ok: after close")
	})
	if a, _, _ := agentIn(d, name); a.PID != fresh.PID {
		t.Fatalf("the reply did not reach the agent :close started (pid %d, want %d)\n%s", a.PID, fresh.PID, d.Dump())
	}
}

// The case "name kept by a restart row": after a reboot an agent waits on its "restart" row under its name,
// and a new agent started under the same name took that tmux session; R then
// brought the old agent back as name-2, and two rows shared one session. The
// name is the waiting agent's: R brings it back under it, and the new agent
// runs under another.
func TestANewAgentDoesNotTakeTheNameOfARestartRow(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	reboot(d)
	pane = d.StartArbor("main")
	toList(d, pane)
	waitRow(d, pane, name, "stopped")
	before := len(d.Agents())
	d.Press(pane, "c", "the start picker", func(s string) bool { return strings.Contains(s, "Start an agent") })
	d.Press(pane, "Enter", "the name question", func(s string) bool { return nameLine.MatchString(s) })
	d.Keys(pane, "C-u")
	d.Type(pane, name)
	d.WaitText(pane, ": "+name)
	d.Keys(pane, "C-f")
	d.Wait("the new agent to run", Timeout, func() bool { return len(d.Agents()) > before })
	d.Keys(pane, "R")
	confirm(d, pane, "y/n")
	d.Wait("the old conversation back", Timeout, func() bool {
		for _, a := range d.Agents() {
			if a.SessionID == old.SessionID {
				return true
			}
		}
		return false
	})
	if a, _, ok := agentIn(d, name); !ok || a.SessionID != old.SessionID {
		t.Fatalf("session %s runs %+v, want the agent that waited on its restart row (conversation %s)\n%s", name, a, old.SessionID, d.Dump())
	}
}

// Regression: with two Arbor windows in
// one tmux session, :close refused the agent. In this plain form (:close in
// the second window, nothing shown) it passes on main: a guard. The form that
// fails is TestCloseWhileShownBesideASecondWindowInTheSameSession.
func TestCloseFromASecondWindowInTheSameSession(t *testing.T) {
	d, one := open(t)
	name, old := ready(d, one)
	two := d.StartArborWindow("main")
	toList(d, two)
	waitRow(d, two, name, "idle")
	selectRow(d, two, name)
	command(d, two, "close")
	s := d.WaitScreen(two, ":close's answer", func(s string) bool {
		return strings.Contains(s, "Close "+name+"?") || strings.Contains(s, "Not closed") || strings.Contains(s, busyNote)
	})
	if !strings.Contains(s, "Close "+name+"?") {
		t.Fatalf(":close in a second window of Arbor's tmux session did not ask\n%s", d.Dump())
	}
	confirm(d, two, "Close "+name+"?")
	waitNewConversation(d, name, old)
	d.WaitText(two, "Closed "+name)
}

// The case "pause right after close": for a few seconds after :close, keys on
// the agent's row were refused for a stale pane (the same family as "reply
// right after close"). w right after :close asks to pause the agent :close
// started.
func TestPauseRightAfterClose(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	closeAgent(d, pane, name)
	d.WaitText(pane, "Closed "+name)
	waitNewConversation(d, name, old)
	selectRow(d, pane, name)
	d.Keys(pane, "w") // once, the instant the close is done
	s := d.WaitScreen(pane, "w's answer", func(s string) bool {
		return strings.Contains(s, "Pause "+name+"?") || strings.Contains(s, "can't") || strings.Contains(s, "doesn't") ||
			strings.Contains(s, "didn't") || strings.Contains(s, "Not paused") || strings.Contains(s, "no record")
	})
	if !strings.Contains(s, "Pause "+name+"?") {
		t.Fatalf("w right after :close was refused\n%s", d.Dump())
	}
}

// The same report, the other way the two windows share a session: the agent
// shown beside the second window sits in that shared session, and :close in
// the first window took it for a process in Arbor's own session.
func TestCloseWhileShownBesideASecondWindowInTheSameSession(t *testing.T) {
	d, one := open(t)
	name, old := ready(d, one)
	two := d.StartArborWindow("main")
	toList(d, two)
	waitRow(d, two, name, "idle")
	show(d, two, name)
	time.Sleep(4 * time.Second) // a poll of window one sees it there
	selectRow(d, one, name)
	command(d, one, "close")
	s := d.WaitScreen(one, ":close's answer", func(s string) bool {
		return strings.Contains(s, "Close "+name+"?") || strings.Contains(s, "Not closed") || strings.Contains(s, busyNote)
	})
	if !strings.Contains(s, "Close "+name+"?") {
		t.Fatalf(":close in the first window of an agent shown beside the second did not ask\n%s", d.Dump())
	}
	confirm(d, one, "Close "+name+"?")
	waitNewConversation(d, name, old)
}
