package scenario

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A new user's machine has no /close command: :close refuses in one
// sentence, types nothing and leaves the agent in its own conversation.
func TestCloseRefusedWithoutACloseCommand(t *testing.T) {
	d, pane := open(t)
	d.NoCloseCommand()
	name, old := ready(d, pane)
	selectRow(d, pane, name)
	command(d, pane, "close")
	d.WaitText(pane, "has no /close command")
	if s := d.Screen(pane); strings.Contains(s, "Close "+name+"?") {
		t.Errorf(":close asked its question without a /close command:\n%s", s)
	}
	if data, _ := os.ReadFile(transcriptOf(d, old)); strings.Contains(string(data), "/close") {
		t.Errorf("/close was typed into the agent:\n%s", data)
	}
	if a, _, ok := agentIn(d, name); !ok || a.PID != old.PID || a.SessionID != old.SessionID {
		t.Errorf("the agent did not stay as it was: %+v (was %+v)", a, old)
	}
	noCopies(d, name)
}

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
	for try := 0; ; try++ {
		command(d, pane, "close")
		if s := d.WaitText(pane, "Not closed"); strings.Contains(s, "transcript") {
			break
		}
		if try == 15 {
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
	d.Keys(pane, "z")
	d.Keys(pane, "c")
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
