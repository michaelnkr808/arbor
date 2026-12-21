package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// w on a project's heading pauses the whole project: one pane, y, then each
// agent is paused the way w on its own row pauses it, the lead last. An agent
// another window started closing after the pane was drawn is looked at again
// before its turn and skipped, with the reason.
func TestPauseOnProjectHeading(t *testing.T) {
	d, pane := open(t)
	lead, proj := makeLead(d, pane)
	reply(d, pane, lead, "first message for "+lead) // a conversation to resume later
	a, _ := ready(d, pane)
	b, _ := ready(d, pane)
	c, _ := ready(d, pane)
	x, oldX := ready(d, pane) // the one a close takes meanwhile
	project := filepath.Base(d.Project)
	team := []string{a, b, c, x}
	selectHeading(d, pane, project, append(team, lead)...)

	// The pane, asked again (n) while Arbor can't tell an agent's pane yet,
	// as the owner would.
	for start := time.Now(); ; {
		d.Keys(pane, "w")
		s := d.WaitText(pane, "Will pause:")
		if !strings.Contains(s, "Skipped:") && strings.Contains(s, "Pause 5 agents of "+project) {
			if !strings.Contains(s, lead+" (the lead, last)") {
				t.Fatalf("the lead is not named last:\n%s", s)
			}
			break
		}
		if time.Since(start) > Timeout {
			t.Fatalf("the pause pane kept skipping agents\n%s", d.Dump())
		}
		d.Keys(pane, "n")
		d.WaitScreen(pane, "the pause pane to go", func(s string) bool { return !strings.Contains(s, "Will pause:") })
		time.Sleep(time.Second)
	}

	// Another window starts closing x while the pane asks.
	now := time.Now()
	ws := workspace.Open(d.ArborHome)
	if err := ws.ClaimClose(workspace.CloseKey(proj.ID, x), workspace.CloseClaim{Token: "1-another-window", Session: x, Until: now.Add(10 * time.Minute)}, now); err != nil {
		t.Fatal(err)
	}
	d.Keys(pane, "y")
	d.WaitText(pane, "Paused 4 of 5 agents of "+project)

	for _, n := range append([]string{a, b, c}, lead) {
		waitRow(d, pane, n, "paused")
		if _, _, ok := agentIn(d, n); ok {
			t.Errorf("%s still runs", n)
		}
	}
	if now, _, ok := agentIn(d, x); !ok || now.PID != oldX.PID {
		t.Errorf("%s, held by a close, was touched: %+v (was %+v)", x, now, oldX)
	}

	// The lead was paused last, and the log says why x was skipped.
	data, _ := os.ReadFile(filepath.Join(d.ArborHome, "log", time.Now().Format("2006-01-02")+".md"))
	log := string(data)
	at := func(name string) int { return strings.Index(log, "Agent \""+name+"\" paused") }
	for _, n := range []string{a, b, c} {
		if at(n) < 0 || at(n) > at(lead) {
			t.Errorf("%s was not paused before the lead %s:\n%s", n, lead, log)
		}
	}
	if !strings.Contains(log, x+": it is being closed in another window") {
		t.Errorf("the log does not say why %s was skipped:\n%s", x, log)
	}
}
