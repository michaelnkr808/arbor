package scenario

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// One request, one approval, for a specialist of a new identity: the lead runs
// "arbor specialist request --file" in its own pane, the inbox shows one item,
// Enter opens its details (the whole identity file), y installs the identity
// and starts the specialist as the project's, with the identity's model and
// its name. A second request of the same kind is declined with n: nothing is
// installed and its draft is gone.

const auditorRole = "---\nname: Auditor\nkind: agent\nbackend: claudecode\nmodel: sonnet\n---\nYou audit the numbers.\n"

// inLeadPane runs arbor with args in a new window of the lead's own tmux
// session (so the command's pane is the lead's) and returns its exit status
// and output.
func inLeadPane(d *Desk, lead string, args ...string) (int, string) {
	d.T.Helper()
	dir, err := os.MkdirTemp(d.Root, "run")
	if err != nil {
		d.T.Fatal(err)
	}
	out, code := filepath.Join(dir, "out"), filepath.Join(dir, "code")
	words := []string{shQuote(filepath.Join(d.bins.Dir, "arbor")), "--config-dir", shQuote(d.ArborHome)}
	for _, a := range args {
		words = append(words, shQuote(a))
	}
	script := strings.Join(words, " ") + " >" + shQuote(out) + " 2>&1; echo $? >" + shQuote(code+".tmp") + "; mv " + shQuote(code+".tmp") + " " + shQuote(code)
	d.Tmux("new-window", "-d", "-t", "="+lead+":", "--", "/bin/sh", "-c", script)
	var status []byte
	d.Wait("arbor "+strings.Join(args, " ")+" in "+lead+"'s pane", Timeout, func() bool {
		status, err = os.ReadFile(code)
		return err == nil
	})
	text, _ := os.ReadFile(out)
	n, err := strconv.Atoi(strings.TrimSpace(string(status)))
	if err != nil {
		d.T.Fatalf("exit status %q", status)
	}
	return n, string(text)
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

// makeLead starts an agent and makes it the project's lead with :lead.
func makeLead(d *Desk, pane string) (string, workspace.Project) {
	d.T.Helper()
	lead := startAgent(d, pane)
	selectRow(d, pane, lead)
	command(d, pane, "lead")
	ws := workspace.Open(d.ArborHome)
	var proj workspace.Project
	d.Wait(lead+" to lead the project", Timeout, func() bool {
		ps, _ := ws.LeadProjects(lead)
		if len(ps) == 1 {
			proj = ps[0]
		}
		return len(ps) == 1
	})
	return lead, proj
}

// answerInInbox opens the inbox (Tab), waits for the request's line, and
// answers it: y after Enter opened its details, or n on the line.
func answerInInbox(d *Desk, pane, line, key string) {
	d.T.Helper()
	if !strings.Contains(d.Screen(pane), "requests ·") {
		d.Keys(pane, "Tab")
	}
	if s := d.WaitText(pane, line); strings.Count(s, line) != 1 || !strings.Contains(s, "requests · 1") {
		d.T.Errorf("the inbox does not show the request as one item:\n%s", s)
	}
	if key == "n" {
		answerAlone(d, pane, "n", "the request to go", func(s string) bool { return !strings.Contains(s, line) })
		return
	}
	d.Press(pane, "Enter", "the request's details", func(s string) bool { return strings.Contains(s, "You audit the numbers.") })
	answerAlone(d, pane, "y", "the request to be answered", func(s string) bool { return !strings.Contains(s, "You audit the numbers.") })
}

func TestNewSpecialistOfANewCraftInOneRequest(t *testing.T) {
	d, pane := open(t)
	lead, proj := makeLead(d, pane)
	file := filepath.Join(d.Root, "auditor.md")
	if err := os.WriteFile(file, []byte(auditorRole), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := inLeadPane(d, lead, "specialist", "request", "--craft", "Auditor", "--why", "the numbers need a second look", "--file", file)
	if code != 0 || !strings.Contains(out, "new specialist named proj-auditor") {
		t.Fatalf("the request: exit %d\n%s", code, out)
	}
	ws := workspace.Open(d.ArborHome)
	reqs, _, _ := ws.ListRequests()
	if len(reqs) != 1 || reqs[0].Kind != workspace.RequestNewSpecialist {
		t.Fatalf("requests: %+v", reqs)
	}
	id := reqs[0].ID

	answerInInbox(d, pane, "new specialist proj-auditor with a new identity Auditor", "y")
	d.Wait("proj-auditor to run", Timeout, func() bool {
		_, _, ok := agentIn(d, "proj-auditor")
		return ok
	})
	if data, err := os.ReadFile(filepath.Join(d.ArborHome, "roles", "auditor.md")); err != nil || string(data) != auditorRole {
		t.Errorf("roles/auditor.md: %q %v", data, err)
	}
	d.Wait("proj-auditor to be the project's specialist", Timeout, func() bool {
		p, _, _ := ws.ProjectByID(proj.ID)
		return p.IsSpecialist("proj-auditor")
	})
	var started string
	for _, l := range strings.Split(d.Calls(), "\n") {
		if strings.Contains(l, "--name proj-auditor") {
			started = l
		}
	}
	if !strings.Contains(started, "--model sonnet") {
		t.Errorf("the specialist's start lacks its identity's model or name:\n%s", d.Calls())
	}
	d.Wait("the request to say started", Timeout, func() bool {
		_, out := inLeadPane(d, lead, "specialist", "status", id)
		return strings.HasPrefix(strings.TrimSpace(out), "started as proj-auditor")
	})

	// A second one, declined: nothing installed, the draft gone.
	other := strings.ReplaceAll(auditorRole, "Auditor", "Scribe")
	if err := os.WriteFile(file, []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out = inLeadPane(d, lead, "specialist", "request", "--craft", "Scribe", "--why", "minutes", "--file", file)
	if code != 0 {
		t.Fatalf("the second request: exit %d\n%s", code, out)
	}
	reqs, _, _ = ws.ListRequests()
	second := reqs[len(reqs)-1]
	answerInInbox(d, pane, "new specialist proj-scribe with a new identity Scribe", "n")
	if _, out := inLeadPane(d, lead, "specialist", "status", second.ID); strings.TrimSpace(out) != "declined" {
		t.Errorf("status after n: %q", out)
	}
	if _, err := os.Stat(filepath.Join(d.ArborHome, "roles", "scribe.md")); !os.IsNotExist(err) {
		t.Errorf("a declined identity was installed: %v", err)
	}
	if _, err := os.Stat(ws.DraftPath(second.ID)); !os.IsNotExist(err) {
		t.Errorf("a declined request's draft stays: %v", err)
	}
	if d.HasSession("proj-scribe") {
		t.Error("a declined specialist started")
	}
}
