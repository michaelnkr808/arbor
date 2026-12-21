package main

import (
	"os"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// arbor specialist request --file (specialist.go): one request for a
// specialist of an identity that does not exist yet, its refusals, and the
// status lines of such a request.

func TestSpecialistRequestWithFileWritesOneRequest(t *testing.T) {
	e := newReqEnv(t)
	e.files["/x/stats.md"] = []byte(newCraft)
	code, out, errs := e.run("%1", "specialist", "request", "--craft", "Stats", "--why", "we need the numbers checked", "--file", "/x/stats.md")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	reqs := e.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests: %+v", reqs)
	}
	r := reqs[0]
	if r.Kind != workspace.RequestNewSpecialist || r.Craft != "Stats" || r.Name != "web-stats" || r.Lead != "boss" || r.Why != "we need the numbers checked" || r.State != workspace.RequestWaiting {
		t.Errorf("request %+v", r)
	}
	if d, err := os.ReadFile(e.ws.DraftPath(r.ID)); err != nil || string(d) != newCraft {
		t.Errorf("draft %q %v", d, err)
	}
	if _, err := os.Stat(e.ws.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Errorf("roles/ got the identity before any approval: %v", err)
	}
	for _, want := range []string{"new specialist named web-stats", "new identity Stats", r.ID, "one answer for both", "status " + r.ID, "in chat"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if _, out, _ := e.run("%1", "specialist", "status", r.ID); strings.TrimSpace(out) != "waiting" {
		t.Errorf("status %q", out)
	}
}

func TestSpecialistRequestWithFileRefusals(t *testing.T) {
	big := newCraft + strings.Repeat("x", workspace.MaxCraftFile)
	cases := []struct {
		name, pane, craft, text string
		setup                   func(e *reqEnv)
		want                    string
	}{
		{"an identity has the name", "%1", "Literature", strings.Replace(newCraft, "Stats", "Literature", 1), nil, "drop --file to ask for a specialist of it"},
		{"an identity has the name in another case", "%1", "literature", strings.Replace(newCraft, "Stats", "literature", 1), nil, "drop --file"},
		{"not a lead", "%2", "Stats", newCraft, nil, "not a project's lead"},
		{"oversize", "%1", "Stats", big, nil, "at most"},
		{"not an identity", "%1", "Stats", "just some words", nil, "not an identity"},
		{"headless", "%1", "Stats", strings.Replace(newCraft, "kind: agent", "kind: headless", 1), nil, "kind: agent"},
		{"prompt_file", "%1", "Stats", strings.Replace(newCraft, "model: sonnet", "prompt_file: ~/x.md", 1), nil, "prompt_file"},
		{"variant of Lead", "%1", "Stats", strings.Replace(newCraft, "model: sonnet", "variant_of: Lead", 1), nil, "variant of Lead"},
		{"names differ", "%1", "Other", newCraft, nil, "make them the same"},
		{"name is Lead", "%1", "Lead", strings.Replace(newCraft, "Stats", "Lead", 1), nil, "drop --file"},
		{"no file to read", "%1", "Stats", "", nil, "could not read"},
		{"too many open", "%1", "Stats", newCraft, func(e *reqEnv) {
			for i := 0; i < workspace.MaxOpenRequests; i++ {
				if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Literature", "--why", "x"); code != 0 {
					e.t.Fatal(errs)
				}
			}
		}, "already has 5 requests"},
		{"the identity waits in a proposal", "%1", "Stats", newCraft, func(e *reqEnv) {
			e.files["/x/p.md"] = []byte(newCraft)
			if code, _, errs := e.run("%1", "craft", "propose", "--name", "Stats", "--file", "/x/p.md"); code != 0 {
				e.t.Fatal(errs)
			}
		}, "already waiting"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newReqEnv(t)
			if c.setup != nil {
				c.setup(e)
			}
			if c.text != "" {
				e.files["/x/f.md"] = []byte(c.text)
			}
			before := len(e.requests())
			drafts, _ := os.ReadDir(e.home + "/" + workspace.DraftsDir)
			code, _, errs := e.run(c.pane, "specialist", "request", "--craft", c.craft, "--why", "x", "--file", "/x/f.md")
			if code == 0 || !strings.Contains(errs, c.want) {
				t.Errorf("exit %d, stderr %q; want %q", code, errs, c.want)
			}
			if got := len(e.requests()); got != before {
				t.Errorf("a refusal wrote a request (%d before, %d after)", before, got)
			}
			if after, _ := os.ReadDir(e.home + "/" + workspace.DraftsDir); len(after) != len(drafts) {
				t.Errorf("a refusal left a draft: %v", after)
			}
		})
	}
	// A missing file is named once.
	e0 := newReqEnv(t)
	if _, _, errs := e0.run("%1", "specialist", "request", "--craft", "Stats", "--why", "x", "--file", "/no/such.md"); strings.Count(errs, "/no/such.md") != 1 {
		t.Errorf("missing file: %q", errs)
	}
	// The real read's error names the path once too.
	_, err := readCapped("/no/such/file.md")
	if got := readError("/no/such/file.md", err).Error(); strings.Count(got, "/no/such/file.md") != 1 {
		t.Errorf("readError: %q", got)
	}
	// An empty --file is a usage error.
	e := newReqEnv(t)
	if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Stats", "--why", "x", "--file", " "); code != 2 || !strings.Contains(errs, "--file needs the path") {
		t.Errorf("empty --file: %d %q", code, errs)
	}
}

// Without --file nothing changed: an unknown identity is still refused.
func TestSpecialistRequestWithoutFileIsUnchanged(t *testing.T) {
	e := newReqEnv(t)
	if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Stats", "--why", "x"); code == 0 || !strings.Contains(errs, "no identity is called") {
		t.Errorf("exit %d, stderr %q", code, errs)
	}
}

// The status of a new specialist's request through each ending.
func TestNewSpecialistStatusLines(t *testing.T) {
	ask := func(e *reqEnv) string {
		t.Helper()
		e.files["/x/stats.md"] = []byte(newCraft)
		if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Stats", "--why", "x", "--file", "/x/stats.md"); code != 0 {
			t.Fatal(errs)
		}
		return e.requests()[0].ID
	}
	status := func(e *reqEnv, id string) string {
		t.Helper()
		_, out, _ := e.run("%1", "specialist", "status", id)
		return strings.TrimSpace(out)
	}
	none := func(string) (bool, error) { return false, nil }

	started := newReqEnv(t)
	id := ask(started)
	snap, _ := started.ws.SnapshotRequest(id)
	res, err := started.ws.BeginApprove(id, snap.Hash, started.now, none, func(string, string) (bool, error) { return false, nil })
	if err != nil {
		t.Fatal(err)
	}
	if got := status(started, id); got != "waiting (the owner approved it; it is starting)" {
		t.Errorf("starting: %q", got)
	}
	if err := started.ws.FinishApprove(id, res.Attempt, "web-stats", started.now); err != nil {
		t.Fatal(err)
	}
	if got := status(started, id); got != "started as web-stats; the identity Stats was installed too" {
		t.Errorf("started: %q", got)
	}

	failed := newReqEnv(t)
	id = ask(failed)
	snap, _ = failed.ws.SnapshotRequest(id)
	res, err = failed.ws.BeginApprove(id, snap.Hash, failed.now, none, func(string, string) (bool, error) { return false, nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failed.ws.AbandonApprove(id, res.Attempt, "the start failed: no tmux"); err != nil {
		t.Fatal(err)
	}
	if got := status(failed, id); !strings.HasPrefix(got, "the identity Stats was installed, but web-stats did not start (the start failed: no tmux); ask again without --file") {
		t.Errorf("installed, not started: %q", got)
	}
	// Asking again without --file works now, under the same name.
	if code, out, errs := failed.run("%1", "specialist", "request", "--craft", "Stats", "--why", "again"); code != 0 || !strings.Contains(out, "named web-stats") {
		t.Errorf("asking again: %d %q %q", code, out, errs)
	}
	// With --file again it is refused: the identity exists now.
	if code, _, errs := failed.run("%1", "specialist", "request", "--craft", "Stats", "--why", "again", "--file", "/x/stats.md"); code == 0 || !strings.Contains(errs, "drop --file") {
		t.Errorf("--file after the install: %d %q", code, errs)
	}

	declined := newReqEnv(t)
	id = ask(declined)
	if _, err := declined.ws.DeclineRequest(id, declined.now); err != nil {
		t.Fatal(err)
	}
	if got := status(declined, id); got != "declined" {
		t.Errorf("declined: %q", got)
	}

	expired := newReqEnv(t)
	id = ask(expired)
	expired.now = expired.now.Add(workspace.RequestTTL)
	if got := status(expired, id); got != "expired" {
		t.Errorf("expired: %q", got)
	}
}

// The request's message reads right for any identity's name: no "a Auditor".
func TestSpecialistRequestMessageReadsRightForAnyName(t *testing.T) {
	for _, craft := range []string{"Auditor", "Engineer", "Literature", "Hour"} {
		e := newReqEnv(t)
		if craft != "Literature" {
			role := strings.Replace(literatureRole, "Literature", craft, 1)
			if err := os.WriteFile(e.ws.RolePath(strings.ToLower(craft)+".md"), []byte(role), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		code, out, errs := e.run("%1", "specialist", "request", "--craft", craft, "--why", "x")
		if code != 0 {
			t.Fatal(errs)
		}
		first, _, _ := strings.Cut(out, "\n")
		if strings.Contains(first, " a "+craft) || !strings.Contains(first, "a specialist of the identity "+craft+", named web-"+strings.ToLower(craft)) {
			t.Errorf("%s: %q", craft, first)
		}
	}
}
