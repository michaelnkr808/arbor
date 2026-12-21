package scenario

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A start that replaces an agent's own previous process (:restart, w on a
// paused agent, bringing a project back) takes the agent's own name again:
// the session its old process is leaving is never a reason to start it as
// NAME-2, with a second Arbor window open all along: no -N session ever
// shows up, and the saved records never hold one agent's name twice.
//
// It used to happen when the start came right after the stop: a poll between
// the start in tmux and its answer (in the starting window or in a second
// one) made a second record of the agent's new process. This scenario no
// longer catches that bug: with the fix taken out it passed all eight runs
// on 2026-12-06, where it failed most runs earlier on this branch. The guards of that
// bug are the unit tests (agentops startunderway_test.go, tracking
// TestReconcileHoldsBackTheNewProcessOfARecordBeingStarted). This stays as
// the check that restarts and resumes, with two windows open, never produce
// a -N session.
func TestStartAgainKeepsItsOwnName(t *testing.T) {
	d, pane := open(t)
	a, oldA := ready(d, pane)
	b, oldB := ready(d, pane)
	project := filepath.Base(d.Project)
	team := []string{a, b}
	// A second Arbor window, open all along: its polls see every start of
	// the first window in the moment before the start's answer is written.
	two := d.StartArborWindow("main")
	toList(d, two)
	for _, n := range team {
		waitRow(d, two, n, "idle")
	}

	// Every session that ever shows up, read all along.
	var mu sync.Mutex
	seen := map[string]bool{}
	doubled := map[string][]string{} // the saved records holding an agent's name, when more than one did, by agent
	p, ok, err := workspace.Open(d.ArborHome).ProjectFor(d.Project)
	if err != nil || !ok {
		t.Fatalf("no project for %s: %v", d.Project, err)
	}
	saved := filepath.Join(d.ArborHome, "projects", p.ID, "session.json")
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			out, _ := d.TmuxErr("list-sessions", "-F", "#{session_name}")
			mu.Lock()
			for _, s := range strings.Fields(out) {
				seen[s] = true
			}
			mu.Unlock()
			// Each window saves what its poll made: a second record of an
			// agent shows up here, whichever window made it.
			if st, err := tree.Load(saved); err == nil {
				holders := map[string][]string{}
				for id, n := range st.Nodes {
					if workspace.RecordHoldsName(n) {
						holders[n.Process.TmuxSession] = append(holders[n.Process.TmuxSession], id+" "+n.Title)
					}
				}
				mu.Lock()
				for _, n := range team {
					if len(holders[n]) > 1 && doubled[n] == nil {
						doubled[n] = holders[n]
					}
				}
				mu.Unlock()
			}
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	copies := func(step string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		for s := range seen {
			for _, n := range team {
				if strings.HasPrefix(s, n+"-") {
					t.Errorf("%s: session %s appeared, a second name for %s\n%s", step, s, n, d.Dump())
				}
			}
		}
		for n, recs := range doubled {
			t.Errorf("%s: two saved records held %s's name: %q", step, n, recs)
			delete(doubled, n)
		}
	}
	defer func() { close(stop); <-done }()

	old := map[string]Agent{a: oldA, b: oldB}
	for round := 0; round < 3; round++ {
		restartAll(d, pane, project, len(team))
		for _, n := range team {
			old[n] = waitSameConversation(d, n, old[n])
		}
		d.WaitText(pane, "Restarted 2 agents")
		for _, n := range team {
			waitRow(d, pane, n, "idle")
		}
		noCopies(d, team...)
		copies(":restart")

		for _, n := range team {
			selectRow(d, pane, n)
			d.Keys(pane, "w")
			confirm(d, pane, "Pause "+n+"?")
			d.Wait(n+" to stop", Timeout, func() bool { _, _, ok := agentIn(d, n); return !ok })
			waitRow(d, pane, n, "paused")
			selectRow(d, pane, n)
			d.Keys(pane, "w") // at once, the moment the row says paused
			old[n] = waitSameConversation(d, n, old[n])
			waitRow(d, pane, n, "idle")
			noCopies(d, team...)
			copies("pause then w")
		}
	}
}

// restartAll runs :restart on the project's heading once it asks about all
// n agents (an agent its poll has not seen idle again yet is left out of the
// question: n, and ask again, as the owner would).
func restartAll(d *Desk, pane, project string, n int) {
	d.T.Helper()
	want := fmt.Sprintf("Restart %d idle agents of %s? y/n", n, project)
	for start := time.Now(); ; {
		selectHeading(d, pane, project)
		commandUntil(d, pane, "restart", "y/n")
		if strings.Contains(d.Screen(pane), want) {
			confirm(d, pane, want)
			return
		}
		if time.Since(start) > Timeout {
			d.T.Fatalf("the restart never asked about all %d agents\n%s", n, d.Dump())
		}
		d.Keys(pane, "n")
		d.WaitScreen(pane, "the question to go", func(s string) bool { return !strings.Contains(s, "y/n") })
		time.Sleep(time.Second)
	}
}
