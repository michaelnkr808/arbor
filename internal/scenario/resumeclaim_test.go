package scenario

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// Two Arbor windows bringing the same agents back at the same moment: each
// agent comes back once, as itself (no name-2 copy), its record follows it,
// and the project's lead stays its lead. The start claim on each
// conversation (agentops startclaim.go) is what makes the second window
// skip it.

// headingPane presses w on the project's heading in pane until the pane
// names every agent with none skipped (Arbor may not tell an agent's pane at
// first), as the owner would ask again, and returns the screen.
func headingPane(d *Desk, pane, project string, team []string, list, title string) string {
	d.T.Helper()
	selectHeading(d, pane, project, team...)
	for start := time.Now(); ; {
		d.Keys(pane, "w")
		s := d.WaitText(pane, list)
		if !strings.Contains(s, "Skipped:") && strings.Contains(s, title) {
			return s
		}
		if time.Since(start) > Timeout {
			d.T.Fatalf("the pane kept skipping agents\n%s", d.Dump())
		}
		d.Keys(pane, "n")
		d.WaitScreen(pane, "the pane to go", func(s string) bool { return !strings.Contains(s, list) })
		time.Sleep(time.Second)
	}
}

// noPauseQuestion answers n to a pause question a w left open in pane (a w
// that came after the other window had brought the agent back asks to pause
// it, as a w on a running agent does).
func noPauseQuestion(d *Desk, pane string) {
	d.T.Helper()
	if strings.Contains(d.Screen(pane), "? y/n") {
		d.Keys(pane, "n")
	}
}

// stillOnce waits a few of Arbor's polls and checks again that each agent
// runs once (a late second start would show by then).
func stillOnce(d *Desk, names ...string) {
	d.T.Helper()
	noCopies(d, names...)
	time.Sleep(4 * time.Second)
	noCopies(d, names...)
}

func TestTwoWindowsBringBackAProjectAtOnce(t *testing.T) {
	d, one := open(t)
	lead, proj := makeLead(d, one)
	reply(d, one, lead, "first message for "+lead)
	a, oldA := ready(d, one)
	b, oldB := ready(d, one)
	oldLead, _, _ := agentIn(d, lead)
	old := map[string]Agent{lead: oldLead, a: oldA, b: oldB}
	project := filepath.Base(d.Project)
	team := []string{lead, a, b}

	headingPane(d, one, project, team, "Will pause:", "Pause 3 agents of "+project)
	d.Keys(one, "y")
	d.WaitText(one, "Paused 3 of 3 agents of "+project)

	two := d.StartArbor("second")
	toList(d, two)
	for _, n := range team {
		waitRow(d, two, n, "paused")
	}
	headingPane(d, one, project, team, "Will bring back:", "Bring back 3 agents of "+project)
	headingPane(d, two, project, team, "Will bring back:", "Bring back 3 agents of "+project)
	d.Keys(one, "y")
	d.Keys(two, "y")
	d.WaitText(one, "Brought back")
	d.WaitText(two, "Brought back")
	for _, n := range team {
		waitSameConversation(d, n, old[n])
	}
	stillOnce(d, team...)

	ws := workspace.Open(d.ArborHome)
	if p, ok, err := ws.ProjectByID(proj.ID); err != nil || !ok || p.Lead != lead {
		t.Errorf("the project's lead is %q, want %s (err %v)", p.Lead, lead, err)
	}
	st, err := tree.Load(ws.SessionPath(proj.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range team {
		count := 0
		for _, node := range st.Nodes {
			if node.Type == tree.NodeAgent && node.Status != tree.StatusKilled && node.Process.TmuxSession == n {
				count++
				if node.Paused {
					t.Errorf("%s's record still says paused", n)
				}
			}
		}
		if count != 1 {
			t.Errorf("%d live records run as %s, want 1", count, n)
		}
		for _, node := range st.Nodes {
			if strings.HasPrefix(node.Process.TmuxSession, n+"-") {
				t.Errorf("a record points at %s", node.Process.TmuxSession)
			}
		}
	}
}

// w on the same paused agent in two windows at once: it comes back once.
func TestTwoWindowsWOnOnePausedAgent(t *testing.T) {
	d, one := open(t)
	a, oldA := ready(d, one)
	act(d, one, a, "w", "the pause question", func(s string) bool { return strings.Contains(s, "Pause "+a+"?") })
	confirm(d, one, "Pause "+a+"?")
	waitRow(d, one, a, "paused")
	two := d.StartArbor("second")
	toList(d, two)
	waitRow(d, two, a, "paused")
	selectRow(d, one, a)
	selectRow(d, two, a)
	d.Keys(one, "w")
	d.Keys(two, "w")
	waitSameConversation(d, a, oldA)
	noPauseQuestion(d, one)
	noPauseQuestion(d, two)
	stillOnce(d, a)
}

// w in one window while R brings the same agent back in the other (after a
// reboot): it comes back once.
func TestWWhileRBringsTheSameAgentBack(t *testing.T) {
	d, pane := open(t)
	a, oldA := ready(d, pane)
	reboot(d)
	one := d.StartArbor("main")
	two := d.StartArbor("second")
	toList(d, one)
	toList(d, two)
	waitRow(d, one, a, "stopped")
	waitRow(d, two, a, "stopped")
	selectRow(d, two, a)
	d.Keys(one, "R")
	d.WaitText(one, "y/n")
	d.Keys(one, "y")
	d.Keys(two, "w")
	waitSameConversation(d, a, oldA)
	noPauseQuestion(d, two)
	stillOnce(d, a)
}

// w in one window, again and again, while :restart brings the same agent
// back in the other: it comes back once.
func TestWWhileRestartBringsTheSameAgentBack(t *testing.T) {
	d, one := open(t)
	a, oldA := ready(d, one)
	two := d.StartArbor("second")
	toList(d, two)
	waitRow(d, two, a, "idle")
	selectRow(d, two, a)
	command(d, one, "restart")
	d.WaitText(one, "y/n")
	d.Keys(one, "y")
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); {
		d.Keys(two, "w")
		time.Sleep(150 * time.Millisecond)
		noPauseQuestion(d, two)
	}
	waitSameConversation(d, a, oldA)
	noPauseQuestion(d, two)
	stillOnce(d, a)
}

// A second window's w on the heading right after the first window paused
// the project, before its own list caught up: the pane counts each agent
// once (no ghost "running, and Arbor has no record of it" copy of a paused
// one), and bringing them back counts them once too.
func TestASecondWindowRightAfterAPauseCountsNoGhosts(t *testing.T) {
	d, one := open(t)
	a, _ := ready(d, one)
	b, _ := ready(d, one)
	project := filepath.Base(d.Project)
	team := []string{a, b}
	two := d.StartArbor("second")
	toList(d, two)
	waitRow(d, two, a, "idle")
	waitRow(d, two, b, "idle")
	selectHeading(d, two, project, team...)

	headingPane(d, one, project, team, "Will pause:", "Pause 2 agents of "+project)
	d.Keys(one, "y")
	d.WaitText(one, "Paused 2 of 2 agents of "+project)
	d.Keys(two, "w") // at once, on the list it had before the pause
	s := d.WaitScreen(two, "an answer to w", func(s string) bool {
		return strings.Contains(s, "Will bring back:") || strings.Contains(s, "Will pause:") || strings.Contains(s, "can be") || strings.Contains(s, "no agent")
	})
	for _, ghost := range []string{"Arbor has no record of it", "of 4", "4 agents"} {
		if strings.Contains(s, ghost) {
			t.Errorf("the pane counts a ghost (%q):\n%s", ghost, s)
		}
	}
	d.Keys(two, "n")
	// The panel's end before the next w: the panel w just opened can still be
	// on the screen and would answer headingPane's wait for itself, so its y
	// came right behind its w, in one read that Arbor refuses as a burst.
	d.WaitScreen(two, "the panel to go", func(s string) bool {
		return !strings.Contains(s, "Will bring back:") && !strings.Contains(s, "Will pause:")
	})
	headingPane(d, two, project, team, "Will bring back:", "Bring back 2 agents of "+project)
	d.Keys(two, "y")
	d.WaitText(two, "Brought back 2 of 2 agents of "+project)
}
