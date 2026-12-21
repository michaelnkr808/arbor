package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/workspace"
)

// arbor specialist and arbor identity (specialist.go): every refusal, the file a
// request leaves, expiry and the status line. tmux is a fake that answers
// for the pane and the sessions the test names; the home is a temp folder.

type reqEnv struct {
	t        *testing.T
	home     string
	ws       *workspace.Workspace
	project  workspace.Project
	now      time.Time
	paneOf   map[string]string // pane id -> its tmux session
	originOf map[string]string // pane id -> its @arbor-origin text
	sessions map[string]bool   // tmux sessions that exist
	files    map[string][]byte
}

const literatureRole = "---\nname: Literature\nkind: agent\nbackend: claudecode\nmodel: opus\neffort: high\npermission: plan\n---\nYou read papers.\n"

func newReqEnv(t *testing.T) *reqEnv {
	t.Helper()
	home := t.TempDir()
	ws := workspace.Open(home)
	dir := filepath.Join(t.TempDir(), "web")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := ws.AddProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.SetProjectLead(p.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.WriteRoleExamples(""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws.RolePath("literature.md"), []byte(literatureRole), 0o600); err != nil {
		t.Fatal(err)
	}
	return &reqEnv{t: t, home: home, ws: ws, project: p, now: time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC),
		paneOf: map[string]string{"%1": "boss", "%2": "someone"}, sessions: map[string]bool{"boss": true, "someone": true}, files: map[string][]byte{}, originOf: map[string]string{}}
}

func (e *reqEnv) ops(pane string) requestOps {
	return requestOps{
		Home: e.home, Now: func() time.Time { return e.now }, Pane: pane,
		Tmux: func(args ...string) (string, error) {
			switch {
			case len(args) == 5 && args[0] == "display-message" && args[3] == pane:
				if s, ok := e.paneOf[pane]; ok {
					return s + "\t" + e.originOf[pane] + "\n", nil
				}
				return "", errors.New("no pane")
			case len(args) == 3 && args[0] == "has-session":
				if e.sessions[strings.TrimPrefix(args[2], "=")] {
					return "", nil
				}
				return "", errors.New("no session")
			}
			e.t.Errorf("unexpected tmux call %q", args)
			return "", errors.New("unexpected")
		},
		ReadFile: func(path string) ([]byte, error) {
			if d, ok := e.files[path]; ok {
				return d, nil
			}
			return nil, os.ErrNotExist
		},
	}
}

// run runs one command line (after "arbor") from pane and returns the exit
// status, stdout and stderr.
func (e *reqEnv) run(pane string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	var code int
	switch args[0] {
	case "specialist":
		code = requestCommand(args[0])(args[1:], &out, &errb, e.ops(pane))
	case "craft", "identity":
		code = requestCommand(args[0])(args[1:], &out, &errb, e.ops(pane))
	}
	return code, out.String(), errb.String()
}

func (e *reqEnv) requests() []workspace.Request {
	e.t.Helper()
	reqs, damaged, err := e.ws.ListRequests()
	if err != nil || damaged != 0 {
		e.t.Fatalf("requests: %v, %d damaged", err, damaged)
	}
	return reqs
}

func TestAskerIsRecognisedWhileShownBesideArbor(t *testing.T) {
	mark := func(session string) string {
		return "43511|%503|$113|" + session + "|@117|1|1|6cea,80x24,0,0,486|2.1.332"
	}
	cases := []struct {
		name, session, origin string
		wantOK                bool
		wantErr               string
	}{
		{"shown lead is accepted", "arbor", mark("boss"), true, ""},
		{"no origin keeps the session", "boss", "", true, ""},
		{"malformed origin falls back to the session", "boss", "not a marker", true, ""},
		{"malformed origin in arbor's session is refused", "arbor", "not a marker", false, "arbor is not a project's lead"},
		{"origin naming a non-lead", "arbor", mark("someone"), false, "someone is not a project's lead"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newReqEnv(t)
			e.paneOf["%7"] = c.session
			e.originOf["%7"] = c.origin
			who, err := whoAsks(e.ws, e.ops("%7"))
			if c.wantOK {
				if err != nil || who.Name != "boss" {
					t.Fatalf("who = %+v, err = %v", who, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("err = %v, want %q", err, c.wantErr)
			}
		})
	}
}

func TestSpecialistRequestWritesOneRequestAndSaysWhatHappensNext(t *testing.T) {
	e := newReqEnv(t)
	code, out, errs := e.run("%1", "specialist", "request", "--craft", "literature", "--why", "we need the related work")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	reqs := e.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests: %+v", reqs)
	}
	r := reqs[0]
	if r.Kind != workspace.RequestSpecialist || r.Craft != "Literature" || r.Name != "web-literature" || r.Lead != "boss" ||
		r.ProjectID != e.project.ID || r.Why != "we need the related work" || r.State != workspace.RequestWaiting {
		t.Errorf("request: %+v", r)
	}
	for _, want := range []string{r.ID, "approves it in Arbor", "status " + r.ID, "in chat"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	info, err := os.Stat(filepath.Join(e.home, workspace.RequestsDir, r.ID+".json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("request file: %v %v", info, err)
	}
	// The default name is taken by the open request now: the next one is -2.
	e.now = e.now.Add(time.Minute)
	if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Literature", "--why", "a second reader"); code != 0 {
		t.Fatal(errs)
	}
	if reqs := e.requests(); len(reqs) != 2 || reqs[1].Name != "web-literature-2" {
		t.Errorf("second name: %+v", reqs)
	}
}

func TestSpecialistRequestRefusals(t *testing.T) {
	cases := []struct {
		name  string
		pane  string
		args  []string
		setup func(e *reqEnv)
		want  string
	}{
		{"no pane", "", []string{"--craft", "Literature", "--why", "x"}, nil, "TMUX_PANE"},
		{"not a lead", "%2", []string{"--craft", "Literature", "--why", "x"}, nil, "not a project's lead"},
		{"unknown identity", "%1", []string{"--craft", "Astrology", "--why", "x"}, nil, "no identity is called"},
		{"Lead is not an identity", "%1", []string{"--craft", "Lead", "--why", "x"}, nil, "not an identity"},
		{"Fold is not an identity", "%1", []string{"--craft", "fold", "--why", "x"}, nil, "not an identity"},
		{"headless is not an identity", "%1", []string{"--craft", "Worker", "--why", "x"}, nil, "not one an agent starts as"},
		{"every name taken", "%1", []string{"--craft", "Literature", "--why", "x"}, func(e *reqEnv) {
			e.sessions["web-literature"] = true
			for i := 2; i <= 9; i++ {
				e.sessions[fmt.Sprintf("web-literature-%d", i)] = true
			}
		}, "every name like web-literature is taken"},
		{"too many open", "%1", []string{"--craft", "Literature", "--why", "x"}, func(e *reqEnv) {
			for i := 0; i < workspace.MaxOpenRequests; i++ {
				if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Literature", "--why", "x"); code != 0 {
					e.t.Fatal(errs)
				}
			}
		}, "already has 5 requests"},
		{"no why", "%1", []string{"--craft", "Literature"}, nil, "--why"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newReqEnv(t)
			if c.setup != nil {
				c.setup(e)
			}
			before := len(e.requests())
			code, _, errs := e.run(c.pane, append([]string{"specialist", "request"}, c.args...)...)
			if code == 0 || !strings.Contains(errs, c.want) {
				t.Errorf("exit %d, stderr %q; want a refusal saying %q", code, errs, c.want)
			}
			if got := len(e.requests()); got != before {
				t.Errorf("a refusal wrote a request (%d before, %d after)", before, got)
			}
		})
	}
}

// A specialist is always named PROJECT-IDENTITY, with -2 when that is taken, with a
// long project name shortened and the identity kept whole, and never by a flag.
func TestSpecialistNameIsProjectDashCraft(t *testing.T) {
	e := newReqEnv(t)
	ask := func() string {
		t.Helper()
		before := len(e.requests())
		if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Literature", "--why", "x"); code != 0 {
			t.Fatal(errs)
		}
		reqs := e.requests()
		if len(reqs) != before+1 {
			t.Fatalf("no new request: %+v", reqs)
		}
		e.now = e.now.Add(time.Minute)
		return reqs[len(reqs)-1].Name
	}
	if got := ask(); got != "web-literature" {
		t.Errorf("normal pair: %q", got)
	}
	e.sessions["web-literature-2"] = true // a tmux session has -2; the open request has the base
	if got := ask(); got != "web-literature-3" {
		t.Errorf("taken names: %q", got)
	}

	// Long project name: shortened from its end, no trailing "-", identity whole.
	long := newReqEnv(t)
	long.project.Name = "a-very-long-project-name-that-goes-on-and-on"
	name, err := specialistName(long.ws, long.ops("%1"), long.project.Name, "Literature")
	if err != nil || name != "a-very-long-project-name-literature" {
		t.Errorf("long project name: %q %v", name, err)
	}
	// The cut falls on a "-": it is not left at the end of the project part.
	if got, err := specialistName(long.ws, long.ops("%1"), "abcdefghijklmnopqrstuvwxyz-a-bcdefgh", "Analysis"); err != nil || got != "abcdefghijklmnopqrstuvwxyz-analysis" {
		t.Errorf("trailing dash: %q %v", got, err)
	}
	// Upper case and dots become a session name, lower case.
	if got, err := specialistName(long.ws, long.ops("%1"), "My.Web", "Literature"); err != nil || got != "my-web-literature" {
		t.Errorf("sanitised: %q %v", got, err)
	}
	// Names that can be cleaned are cleaned, not refused.
	for project, want := range map[string]string{"_scratch": "scratch-literature", "My Project (v2)": "my-project-v2-literature", "Café Lab": "caf-lab-literature"} {
		if got, err := specialistName(long.ws, long.ops("%1"), project, "Literature"); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", project, got, err, want)
		}
	}
	if _, err := specialistName(long.ws, long.ops("%1"), "日本語", "Literature"); err == nil || !strings.Contains(err.Error(), "no letters or digits") {
		t.Errorf("nothing usable left: %v", err)
	}
	// No room for any project part: refused with a reason.
	if _, err := specialistName(long.ws, long.ops("%1"), "proj", strings.Repeat("c", 36)); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("an identity with no room for a project part: %v", err)
	}
}

// --name is gone: it exits 2 with the usage and one sentence, writing nothing.
func TestSpecialistRequestRefusesName(t *testing.T) {
	e := newReqEnv(t)
	code, _, errs := e.run("%1", "specialist", "request", "--craft", "Literature", "--name", "mine", "--why", "x")
	if code != 2 || !strings.Contains(errs, "Specialists are always named PROJECT-IDENTITY.") || !strings.Contains(errs, "arbor specialist request --identity NAME --why") {
		t.Errorf("exit %d, stderr %q", code, errs)
	}
	if n := len(e.requests()); n != 0 {
		t.Errorf("a refused --name wrote %d requests", n)
	}
}

func TestRequestStatusAndExpiry(t *testing.T) {
	e := newReqEnv(t)
	if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Literature", "--why", "x"); code != 0 {
		t.Fatal(errs)
	}
	id := e.requests()[0].ID
	status := func() string {
		code, out, errs := e.run("%1", "specialist", "status", id)
		if code != 0 {
			t.Fatalf("status: %d %s", code, errs)
		}
		return strings.TrimSpace(out)
	}
	if got := status(); got != "waiting" {
		t.Errorf("fresh: %q", got)
	}
	e.now = e.now.Add(23 * time.Hour)
	if got := status(); got != "waiting" {
		t.Errorf("after 23h: %q", got)
	}
	e.now = e.now.Add(time.Hour)
	if got := status(); got != "expired" {
		t.Errorf("after 24h: %q", got)
	}
	// An expired request no longer counts as open: the name is free again.
	if taken, _ := e.ws.AgentNameTaken("literature", e.now); taken {
		t.Error("an expired request still holds its name")
	}
	if code, _, errs := e.run("%1", "specialist", "status", "../../etc/passwd"); code == 0 || !strings.Contains(errs, "not a request id") {
		t.Errorf("a path as id: %d %q", code, errs)
	}
	if code, _, _ := e.run("%1", "specialist", "status", "r20261126-120000-abcdef"); code == 0 {
		t.Error("an unknown id was found")
	}

	// The answers' words.
	e.now = e.now.Add(-24 * time.Hour)
	snap, err := e.ws.SnapshotRequest(id)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.ws.BeginApprove(id, snap.Hash, e.now, func(string) (bool, error) { return false, nil }, func(string, string) (bool, error) { return false, nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := e.ws.FinishApprove(id, res.Attempt, "literature", e.now); err != nil {
		t.Fatal(err)
	}
	if got := status(); got != "started as literature" {
		t.Errorf("started: %q", got)
	}
}

func TestDeclinedStatus(t *testing.T) {
	e := newReqEnv(t)
	if code, _, errs := e.run("%1", "specialist", "request", "--craft", "Literature", "--why", "x"); code != 0 {
		t.Fatal(errs)
	}
	id := e.requests()[0].ID
	if _, err := e.ws.DeclineRequest(id, e.now); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := e.run("%1", "specialist", "status", id); strings.TrimSpace(out) != "declined" {
		t.Errorf("declined: %q", out)
	}
}

const newCraft = "---\nname: Stats\nkind: agent\nbackend: claudecode\nmodel: sonnet\n---\nYou check the statistics.\n"

func TestCraftProposeCopiesIntoDraftsOnly(t *testing.T) {
	e := newReqEnv(t)
	e.files["/x/stats.md"] = []byte(newCraft)
	code, out, errs := e.run("%1", "craft", "propose", "--name", "Stats", "--file", "/x/stats.md")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	reqs := e.requests()
	if len(reqs) != 1 || reqs[0].Kind != workspace.RequestCraft || reqs[0].Craft != "Stats" {
		t.Fatalf("requests: %+v", reqs)
	}
	if !strings.Contains(out, reqs[0].ID) || !strings.Contains(out, "approves it in Arbor") {
		t.Errorf("output: %s", out)
	}
	draft, err := os.ReadFile(e.ws.DraftPath(reqs[0].ID))
	if err != nil || string(draft) != newCraft {
		t.Errorf("draft: %q %v", draft, err)
	}
	if _, err := os.Stat(e.ws.RolePath("stats.md")); !os.IsNotExist(err) {
		t.Errorf("roles/ got the identity before any approval: %v", err)
	}
}

func TestCraftProposeRefusals(t *testing.T) {
	big := newCraft + strings.Repeat("x", workspace.MaxCraftFile)
	cases := []struct {
		name, pane, craft, text, want string
	}{
		{"not a lead", "%2", "Stats", newCraft, "not a project's lead"},
		{"oversize", "%1", "Stats", big, "at most"},
		{"not an identity", "%1", "Stats", "just some words", "not an identity"},
		{"headless", "%1", "Stats", strings.Replace(newCraft, "kind: agent", "kind: headless", 1), "kind: agent"},
		{"prompt_file", "%1", "Stats", strings.Replace(newCraft, "model: sonnet", "prompt_file: ~/x.md", 1), "prompt_file"},
		{"variant of Lead", "%1", "Stats", strings.Replace(newCraft, "model: sonnet", "variant_of: Lead", 1), "variant of Lead"},
		{"name already in roles", "%1", "Literature", strings.Replace(newCraft, "Stats", "Literature", 1), "already in roles"},
		{"name is Lead", "%1", "Lead", strings.Replace(newCraft, "Stats", "Lead", 1), "not an identity name"},
		{"names differ", "%1", "Other", newCraft, "make them the same"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newReqEnv(t)
			e.files["/x/f.md"] = []byte(c.text)
			code, _, errs := e.run(c.pane, "craft", "propose", "--name", c.craft, "--file", "/x/f.md")
			if code == 0 || !strings.Contains(errs, c.want) {
				t.Errorf("exit %d, stderr %q; want %q", code, errs, c.want)
			}
			if n := len(e.requests()); n != 0 {
				t.Errorf("a refusal wrote %d requests", n)
			}
			entries, _ := os.ReadDir(filepath.Join(e.home, workspace.DraftsDir))
			if len(entries) != 0 {
				t.Errorf("a refusal left a draft: %v", entries)
			}
		})
	}
}

func TestReadCappedStopsAtTheLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.md")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 3*workspace.MaxCraftFile), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := readCapped(path)
	if err != nil || len(data) != workspace.MaxCraftFile+1 {
		t.Errorf("read %d bytes, %v", len(data), err)
	}
	if _, err := readCapped(filepath.Dir(path)); err == nil {
		t.Error("a folder was read")
	}
}
