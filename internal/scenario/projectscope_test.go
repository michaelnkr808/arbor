package scenario

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The project-wide form of a command: typed with the list's cursor on a
// project's heading, it acts on that whole project.

// selectHeading moves the list cursor up onto the heading of project (k),
// past every agent row under it.
func selectHeading(d *Desk, pane, project string, agents ...string) {
	d.T.Helper()
	isHeading := func(s string) bool {
		cur := bottomAndCursor(s)
		_, row, _ := strings.Cut(cur, " | ")
		if !strings.Contains(row, project) {
			return false
		}
		for _, a := range agents {
			if strings.Contains(row, " "+a+" ") {
				return false
			}
		}
		return true
	}
	for try := 0; try < 12; try++ {
		var s string
		d.Wait("no question open before k", Timeout, func() bool { s = d.Screen(pane); return !questionOpen(s) })
		if isHeading(s) {
			return
		}
		before := cursorIndex(s)
		d.Keys(pane, "k")
		for end := time.Now().Add(Timeout); time.Now().Before(end) && cursorIndex(d.Screen(pane)) == before; {
			time.Sleep(20 * time.Millisecond)
		}
	}
	d.T.Fatalf("could not put the cursor on the heading of %s\n%s", project, d.Dump())
}

// closeAllUntil runs :close on the heading the cursor is on until its pane
// lists every one of names to close and skips none (an agent Arbor saw
// working a moment ago is skipped; n closes the pane and it is asked again,
// as the owner would), then answers y.
func closeAllUntil(d *Desk, pane string, names ...string) {
	d.T.Helper()
	for start := time.Now(); ; {
		command(d, pane, "close")
		s := d.WaitText(pane, "Will close:")
		all := !strings.Contains(s, "Skipped:")
		for _, n := range names {
			all = all && strings.Contains(s, n)
		}
		if all {
			d.Keys(pane, "y")
			d.WaitScreen(pane, "y to start the project's close", func(s string) bool { return !strings.Contains(s, "Will close:") })
			return
		}
		if time.Since(start) > Timeout {
			d.T.Fatalf("the close pane kept skipping agents\n%s", d.Dump())
		}
		d.Keys(pane, "n")
		d.WaitScreen(pane, "the close pane to go", func(s string) bool { return !strings.Contains(s, "Will close:") })
		time.Sleep(time.Second)
	}
}

// :close on the project's heading closes each of its agents: /close, then
// each starts again as a new conversation, and the last notice says so.
func TestCloseOnProjectHeading(t *testing.T) {
	d, pane := open(t)
	a, oldA := ready(d, pane)
	b, oldB := ready(d, pane)
	project := filepath.Base(d.Project)
	selectHeading(d, pane, project, a, b)
	closeAllUntil(d, pane, a, b)
	waitNewConversation(d, a, oldA)
	waitNewConversation(d, b, oldB)
	d.WaitText(pane, "Closed 2 of 2 agents of "+project)
	noCopies(d, a, b)
}

// :restart on the project's heading asks about that project's agents and
// restarts each in its own conversation.
func TestRestartOnProjectHeading(t *testing.T) {
	d, pane := open(t)
	a, oldA := ready(d, pane)
	b, oldB := ready(d, pane)
	project := filepath.Base(d.Project)
	selectHeading(d, pane, project, a, b)
	commandUntil(d, pane, "restart", "of "+project+"? y/n")
	confirm(d, pane, "of "+project+"? y/n")
	waitSameConversation(d, a, oldA)
	waitSameConversation(d, b, oldB)
	d.WaitText(pane, "Restarted 2 agents")
	waitRow(d, pane, a, "idle")
	waitRow(d, pane, b, "idle")
	noCopies(d, a, b)
}
