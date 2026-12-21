package scenario

import (
	"strings"
	"testing"
)

// Regression: claude started by hand, with flags of their
// own, in another window of the tmux session Arbor runs in was listed, but A
// and r refused it ("That's the session Arbor runs in; Arbor never types into
// it"). Arbor is its own pane, not its whole session: the agent is answered,
// replied to, shown beside Arbor and put back like any other, and the
// deliberate refusal for an agent shown beside Arbor stays.
func TestAgentInAnotherWindowOfArborsSession(t *testing.T) {
	d, arbor := open(t)
	// A second window of Arbor's own session ("main"), the owner's claude in
	// it, which at once asks a permission question.
	agent := d.Tmux("new-window", "-d", "-t", "main:", "-c", d.Project, "-P", "-F", "#{pane_id}",
		"--", "claude", "--name", "byhand", "--model", "haiku", "make a file, ask permission")
	d.WaitText(agent, "Do you want to make this edit")
	waitRow(d, arbor, "byhand")

	// A answers its question (3: No).
	act(d, arbor, "byhand", "A", "answer mode", func(s string) bool { return strings.Contains(s, "1-3") || strings.Contains(s, "answer") })
	d.Keys(arbor, "3")
	d.WaitText(agent, "Not allowed, so I did nothing.")

	// r replies to it.
	act(d, arbor, "byhand", "r", "the reply box", func(s string) bool { return strings.Contains(s, "Reply to") })
	d.Type(arbor, "hello from arbor")
	d.WaitText(arbor, "> hello from arbor")
	d.Keys(arbor, "Enter")
	d.WaitText(agent, "ok: hello from arbor")

	// Shown beside Arbor: it joins Arbor's window, and r there says to type
	// in it directly (the deliberate refusal for a shown agent).
	show(d, arbor, "byhand")
	if got := d.WindowPanes(arbor); len(got) != 2 || got[1] != agent && got[0] != agent {
		t.Fatalf("Arbor's window holds %v, want Arbor and %s\n%s", got, agent, d.Dump())
	}
	d.Keys(arbor, "r")
	d.WaitScreen(arbor, "type in it directly", func(s string) bool {
		return strings.Contains(strings.Join(strings.Fields(bottomLines(s)), " "), "type in it directly")
	})
	leaveRDidNothing(d, arbor) // that r did nothing: Esc ends its state and does nothing else

	// Put back: the agent goes back to its own window of Arbor's session, and
	// Arbor's pane is untouched.
	d.Keys(arbor, "Escape")
	d.Wait("byhand to go back to its window", Timeout, func() bool { return len(d.WindowPanes(arbor)) == 1 })
	var back Pane
	for _, p := range d.Panes() {
		if p.ID == agent {
			back = p
		}
	}
	if back.Session != "main" || len(d.WindowPanes(agent)) != 1 || d.WindowPanes(arbor)[0] != arbor {
		t.Fatalf("after the put-back: agent %+v, its window %v, Arbor's %v\n%s", back, d.WindowPanes(agent), d.WindowPanes(arbor), d.Dump())
	}
	d.WaitScreen(arbor, "Arbor's pane to show the list again", onList)
}
