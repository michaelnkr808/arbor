package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The first-run offer: plain "arbor" in an unused Arbor home, in a terminal,
// offers to bring existing Claude Code work in before its screen starts
// (cmd/arbor firstrun.go). The desks say no to it up front (New); these
// tests take that answer away (FreshHome).

// startPlain starts plain "arbor" in a pane of its own on the desk's server,
// in the project folder, through a shell that says how it ended
// ("arbor-exit=N") and stays. The scan sees no running programs
// (ARBOR_SCENARIO_SETUP_NO_PROCS), so the claude sessions of whoever runs the
// suite never reach the offer, and waits as long as a loaded machine needs.
func startPlain(d *Desk, session string, env ...string) string {
	d.T.Helper()
	line := "trap : INT; /usr/bin/env ARBOR_SCENARIO_SETUP_NO_PROCS=1 ARBOR_SCENARIO_OFFER_WAIT=60s " + strings.Join(append(env, ""), " ") +
		filepath.Join(d.bins.Dir, "arbor") + " --config-dir " + d.ArborHome + "; echo arbor-exit=$?; exec sleep 3600"
	return d.Tmux("new-session", "-d", "-s", session, "-x", "200", "-y", "50", "-P", "-F", "#{pane_id}", "-c", d.Project,
		"--", "/bin/sh", "-c", line)
}

// workedIn leaves a recent Claude Code conversation in dir in the desk's
// ~/.claude, so setup's scan finds dir as a folder to bring in.
func workedIn(d *Desk, dir string) {
	d.T.Helper()
	transcript := filepath.Join(d.Home, ".claude", "projects", "proj", "a1.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		d.T.Fatal(err)
	}
	if err := os.WriteFile(transcript, []byte("{\"type\":\"user\",\"cwd\":\""+dir+"\"}\n"), 0o644); err != nil {
		d.T.Fatal(err)
	}
}

// offerAnswer is what setup-offer.json remembers, "" when there is none.
func offerAnswer(d *Desk) string {
	d.T.Helper()
	data, err := os.ReadFile(filepath.Join(d.ArborHome, OfferFile))
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		d.T.Fatal(err)
	}
	var a struct {
		Answer string `json:"answer"`
	}
	if err := json.Unmarshal(data, &a); err != nil {
		d.T.Fatalf("setup-offer.json: %v\n%s", err, data)
	}
	return a.Answer
}

// arborDrawn reports whether Arbor's own screen (Home) is up.
func arborDrawn(s string) bool {
	return onHome(s) && !strings.Contains(s, "Welcome to Arbor") && !strings.Contains(s, "Arbor setup:")
}

const offerAsks = "Go through the checklist now?"

// y at the offer goes through setup's own checklist; Arbor starts once it
// has ended, with the folder added, and the answer is remembered.
func TestFirstRunOfferYesGoesThroughTheChecklist(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.FreshHome()
	workedIn(d, d.Project)
	pane := startPlain(d, "first")
	s := d.WaitText(pane, "Welcome to Arbor", offerAsks)
	for _, want := range []string{"Folders you worked in over the last 14 days", d.Project + ": a temporary folder, so not ticked", "Nothing changes until you say yes in the checklist.", "\"arbor setup\" shows it any time"} {
		if !strings.Contains(s, want) {
			t.Errorf("the offer does not say %q:\n%s", want, s)
		}
	}
	d.Type(pane, "y")
	d.Keys(pane, "Enter")
	// The desk's folders are temporary ones, so the folder is unticked: tick
	// it, then yes, as in "arbor setup".
	d.WaitText(pane, "Arbor setup: what Arbor found on this computer", " 1 [ ] ", "y to add the ticked folders")
	d.Type(pane, "1")
	d.Keys(pane, "Enter")
	d.WaitText(pane, " 1 [x] ")
	d.Type(pane, "y")
	d.Keys(pane, "Enter")
	// What the checklist did stays readable until Enter.
	d.WaitText(pane, "1 project added.", "Press Enter to open Arbor.")
	if a := offerAnswer(d); a != "yes" {
		t.Errorf("once the checklist ended, remembered %q, want yes", a)
	}
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "Arbor after the checklist", arborDrawn)
	if a := offerAnswer(d); a != "yes" {
		t.Errorf("remembered %q, want yes", a)
	}
	if _, err := os.Stat(filepath.Join(d.ArborHome, "setup.json")); err != nil {
		t.Errorf("the checklist's y left no setup.json: %v", err)
	}
	if paths := projectPaths(d); len(paths) != 1 || paths[0] != d.Project {
		t.Errorf("projects: %v, want %s", paths, d.Project)
	}
}

// n at the offer starts Arbor at once; the next start does not ask again.
func TestFirstRunOfferNoStartsArborAndIsNotAskedAgain(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.FreshHome()
	workedIn(d, d.Project)
	pane := startPlain(d, "first")
	d.WaitText(pane, offerAsks)
	d.Type(pane, "n")
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "Arbor after n", arborDrawn)
	if a := offerAnswer(d); a != "no" {
		t.Errorf("remembered %q, want no", a)
	}
	if _, err := os.Stat(filepath.Join(d.ArborHome, "setup.json")); !os.IsNotExist(err) {
		t.Errorf("n wrote setup.json: %v", err)
	}
	d.Keys(pane, "q")
	d.WaitText(pane, "arbor-exit=0")

	// The second start opens Arbor straight away: once it has quit, the
	// pane's own screen shows no offer.
	again := startPlain(d, "second")
	d.WaitScreen(again, "Arbor on the second start", arborDrawn)
	d.Keys(again, "q")
	s := d.WaitText(again, "arbor-exit=0")
	if strings.Contains(s, "Welcome to Arbor") || strings.Contains(s, offerAsks) {
		t.Errorf("the second start asked again:\n%s", s)
	}
}

// Ctrl-C at the offer's question quits Arbor, changes nothing and remembers
// nothing: the next start asks again.
func TestFirstRunOfferCtrlCQuitsAndRemembersNothing(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.FreshHome()
	workedIn(d, d.Project)
	pane := startPlain(d, "first")
	d.WaitText(pane, offerAsks)
	d.Keys(pane, "C-c")
	d.WaitText(pane, "Quit: nothing was changed.", "arbor-exit=130")
	entries, err := os.ReadDir(d.ArborHome)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("Ctrl-C left %v in Arbor's home", names)
	}
}

// q in the checklist after y leaves without deciding: nothing is remembered,
// and Arbor starts once Enter is pressed.
func TestFirstRunOfferQuitInTheChecklistRemembersNothing(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.FreshHome()
	workedIn(d, d.Project)
	pane := startPlain(d, "first")
	d.WaitText(pane, offerAsks)
	d.Type(pane, "y")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "y to add the ticked folders")
	d.Type(pane, "q")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "Quit: nothing was changed.", "Press Enter to open Arbor.")
	if a := offerAnswer(d); a != "" {
		t.Errorf("q in the checklist remembered %q", a)
	}
	d.Keys(pane, "Enter")
	d.WaitScreen(pane, "Arbor after q", arborDrawn)
	if a := offerAnswer(d); a != "" {
		t.Errorf("q in the checklist remembered %q", a)
	}
}

// In a pane a first start outside tmux opened (it closes with Arbor), Ctrl-C
// at the question leaves its line readable until Enter, then quits with
// nothing written.
func TestFirstRunOfferCtrlCInARelaunchedPaneWaitsForEnter(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.FreshHome()
	workedIn(d, d.Project)
	pane := startPlain(d, "first", "ARBOR_SETUP_OFFER=ask")
	d.WaitText(pane, offerAsks)
	d.Keys(pane, "C-c")
	d.WaitText(pane, "Quit: nothing was changed.", "Press Enter to close.")
	d.Keys(pane, "Enter")
	d.WaitText(pane, "arbor-exit=130")
	if entries, err := os.ReadDir(d.ArborHome); err != nil || len(entries) != 0 {
		t.Errorf("Ctrl-C left %d entries in Arbor's home (%v)", len(entries), err)
	}
}

// A first start that found no person at its terminal ("arbor </dev/null"
// outside tmux) hands "skip" on: the Arbor in the tmux pane makes no offer.
func TestFirstRunOfferSkippedWhenTheFirstStartHadNoPerson(t *testing.T) {
	t.Parallel()
	d := New(t, bins)
	d.FreshHome()
	workedIn(d, d.Project)
	pane := startPlain(d, "first", "ARBOR_SETUP_OFFER=skip")
	d.WaitScreen(pane, "Arbor without the offer", arborDrawn)
	d.Keys(pane, "q")
	s := d.WaitText(pane, "arbor-exit=0")
	if strings.Contains(s, "Welcome to Arbor") || strings.Contains(s, offerAsks) {
		t.Errorf("the offer showed after a skip:\n%s", s)
	}
	if a := offerAnswer(d); a != "" {
		t.Errorf("remembered %q", a)
	}
}
