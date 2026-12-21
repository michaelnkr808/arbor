package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// w on a project's heading pauses the project; once all of it is paused, w
// on the heading again brings it all back: one pane that names them, y, then
// each agent is resumed the way w on its own paused row resumes it, the lead
// first. Each comes back once, continuing its own conversation.
func TestResumeOnProjectHeading(t *testing.T) {
	d, pane := open(t)
	lead, _ := makeLead(d, pane)
	reply(d, pane, lead, "first message for "+lead) // a conversation to resume
	a, oldA := ready(d, pane)
	b, oldB := ready(d, pane)
	oldLead, _, ok := agentIn(d, lead)
	if !ok {
		t.Fatalf("no agent runs as %s\n%s", lead, d.Dump())
	}
	old := map[string]Agent{lead: oldLead, a: oldA, b: oldB}
	project := filepath.Base(d.Project)
	team := []string{lead, a, b}

	// askUntil presses w on the heading until the pane names every agent
	// with none skipped (Arbor may not tell an agent's pane at first), as the
	// owner would ask again.
	askUntil := func(list, title string) string {
		t.Helper()
		selectHeading(d, pane, project, team...)
		for start := time.Now(); ; {
			d.Keys(pane, "w")
			s := d.WaitText(pane, list)
			if !strings.Contains(s, "Skipped:") && strings.Contains(s, title) {
				return s
			}
			if time.Since(start) > Timeout {
				t.Fatalf("the pane kept skipping agents\n%s", d.Dump())
			}
			d.Keys(pane, "n")
			d.WaitScreen(pane, "the pane to go", func(s string) bool { return !strings.Contains(s, list) })
			time.Sleep(time.Second)
		}
	}

	askUntil("Will pause:", "Pause 3 agents of "+project)
	d.Keys(pane, "y")
	d.WaitText(pane, "Paused 3 of 3 agents of "+project)
	for _, n := range team {
		waitRow(d, pane, n, "paused")
		if _, _, ok := agentIn(d, n); ok {
			t.Fatalf("%s still runs after the pause", n)
		}
	}

	s := askUntil("Will bring back:", "Bring back 3 agents of "+project)
	if !strings.Contains(s, lead+" (the lead, first)") {
		t.Fatalf("the lead is not named first:\n%s", s)
	}
	d.Keys(pane, "y")
	d.WaitText(pane, "Brought back 3 of 3 agents of "+project)

	now := map[string]Agent{}
	for _, n := range team {
		now[n] = waitSameConversation(d, n, old[n])
	}
	// Once each: a moment later every one is still the process that came
	// back, alone in its session, and the log says each was resumed once.
	time.Sleep(3 * time.Second)
	for _, n := range team {
		again, _, ok := agentIn(d, n)
		if !ok || again.PID != now[n].PID {
			t.Errorf("%s was started again: %+v, was %+v", n, again, now[n])
		}
		count := 0
		for _, p := range d.Panes() {
			if p.Session == n {
				count++
			}
		}
		if count != 1 {
			t.Errorf("%s has %d panes", n, count)
		}
	}
	data, _ := os.ReadFile(filepath.Join(d.ArborHome, "log", time.Now().Format("2006-01-02")+".md"))
	log := string(data)
	at := func(name string) int { return strings.Index(log, "Agent \""+name+"\" resumed") }
	for _, n := range team {
		if c := strings.Count(log, "Agent \""+n+"\" resumed"); c != 1 {
			t.Errorf("%s resumed %d times:\n%s", n, c, log)
		}
	}
	for _, n := range []string{a, b} {
		if at(lead) < 0 || at(n) < at(lead) {
			t.Errorf("%s came back before the lead %s:\n%s", n, lead, log)
		}
	}
}
