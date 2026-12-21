package scenario

import (
	"strings"
	"testing"
	"time"
)

// ":close NAME" and ":restart NAME" act on the agent named, wherever the
// cursor is (":close xa" asked "Close wa?", the cursor's
// agent, and ":restart NAME" restarted every idle agent). A name no agent
// has is refused in one line.
func TestCloseAndRestartByName(t *testing.T) {
	d, pane := open(t)
	a, oldA := ready(d, pane)
	b, oldB := ready(d, pane)
	c, oldC := ready(d, pane)

	selectRow(d, pane, a)
	command(d, pane, "close nosuchagent")
	d.WaitText(pane, "No agent is named nosuchagent")
	command(d, pane, "restart nosuchagent")
	d.WaitText(pane, "No agent is named nosuchagent")

	// The cursor is on a; :close c closes c and leaves a alone.
	commandUntil(d, pane, "close "+c, "Close "+c+"?")
	if s := d.Screen(pane); strings.Contains(s, "Close "+a+"?") {
		t.Fatalf(":close %s asked about %s:\n%s", c, a, s)
	}
	confirm(d, pane, "Close "+c+"?")
	waitNewConversation(d, c, oldC)
	d.WaitText(pane, "Closed "+c)
	if now, _, ok := agentIn(d, a); !ok || now.PID != oldA.PID || now.SessionID != oldA.SessionID {
		t.Errorf(":close %s touched %s: %+v (was %+v)", c, a, now, oldA)
	}

	// The cursor is on a again; :restart b restarts b only.
	selectRow(d, pane, a)
	commandUntil(d, pane, "restart "+b, "y/n")
	if s := d.Screen(pane); !strings.Contains(s, "Restart 1 idle agent") {
		t.Fatalf(":restart %s did not ask about one agent:\n%s", b, s)
	}
	confirm(d, pane, "y/n")
	waitSameConversation(d, b, oldB)
	d.WaitText(pane, "Restarted")
	if now, _, ok := agentIn(d, a); !ok || now.PID != oldA.PID {
		t.Errorf(":restart %s restarted %s too: %+v (was %+v)", b, a, now, oldA)
	}
	noCopies(d, a, b, c)
}

// :close on an agent just closed (a new conversation with nothing saved
// yet) is refused, and the whole reason is readable on a narrow screen with
// the agent shown beside Arbor, where Arbor's pane is only the list (the
// a user saw it cut off; notices wrap, this keeps it so).
func TestCloseRefusalOfAFreshAgentWrapsOnANarrowScreen(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	closeAgent(d, pane, name)
	waitNewConversation(d, name, old)
	d.WaitText(pane, "Closed "+name)
	d.Tmux("resize-window", "-t", pane, "-x", "80", "-y", "24")
	for start := time.Now(); ; {
		command(d, pane, "close")
		if s := d.WaitText(pane, "Not closed"); strings.Contains(s, "transcript") {
			break
		}
		if time.Since(start) > Timeout {
			t.Fatalf(":close never gave the fresh agent's reason\n%s", d.Dump())
		}
		time.Sleep(time.Second) // right after the close Arbor may not have matched the new process yet
	}
	show(d, pane, name)
	command(d, pane, "close")
	s := d.WaitText(pane, "Not closed")
	flat := strings.Join(strings.Fields(s), " ")
	if !strings.Contains(flat, "no saved transcript yet, so it can't be resumed") || strings.Contains(s, "…") {
		t.Errorf("the refusal is not whole on an 80-column screen:\n%s", s)
	}
}

// :close NAME on an agent whose project is folded on the list says so, and
// asks nothing.
func TestCloseByNameInAFoldedProject(t *testing.T) {
	d, pane := open(t)
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	typeByHand(d, pane, "zc", slowGap)
	d.WaitScreen(pane, "the project folded", func(s string) bool { return rowOf(s, name) == "" })
	command(d, pane, "close "+name)
	s := d.WaitText(pane, "Not closed")
	if flat := strings.Join(strings.Fields(s), " "); !strings.Contains(flat, "its project is folded") || strings.Contains(s, "Close "+name+"?") {
		t.Errorf(":close %s in a folded project:\n%s", name, s)
	}
	if a, _, ok := agentIn(d, name); !ok || a.PID != old.PID {
		t.Errorf("the agent did not stay as it was: %+v", a)
	}
}

func TestFoldChordInOneReadIsNotTaken(t *testing.T) {
	d, pane := open(t)
	name, _ := ready(d, pane)
	selectRow(d, pane, name)
	d.Burst(pane, "z", "c")
	d.WaitText(pane, "2 keys arrived at once and none was taken")
	if s := d.Screen(pane); rowOf(s, name) == "" {
		t.Errorf("the project folded from z c in one read:\n%s", s)
	}
}
