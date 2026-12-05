package agentsview

import (
	"context"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests run whole polls (a stand-in claude that lists the sessions, the
// fake tmux, a temporary cards folder and a fake process table) for the agents
// Arbor started that it may have no memory of: the pane shown beside Arbor
// keeps its own session in every answer, and an agent whose start left
// Arbor's marks is recognised as Arbor's own (agents_outside.go). Nothing here
// touches the real ~/.claude, the real tmux or the real Arbor home.

// pollAgent is one listed Claude process of a poll rig.
type pollAgent struct {
	id, sid, session, pane string
	pid                    int
	cwd                    string
	mark                   string // the session's @arbor-project, "" for none
	status                 string // the card's status; "" is idle
	args                   []string
	flags                  string // the session's @arbor-flags option (tmuxdesk.EncodeFlagsOption), "" for none
	wrappers               []int  // the shells between the pane and claude (the pane's own process first), none when claude is the pane's process
}

// pollRig is a State whose poll reads made-up processes.
type pollRig struct {
	s           *State
	h           *fakeHost
	web, api    workspace.Project
	cards       string
	procs       *fakeProcs
	panes, list string
	sessions    string // the file list-sessions prints
	agents      []pollAgent
	shown       map[string]string // the fake sidebar's origins
	own         string            // the tmux session Arbor runs in
	argv        map[int][]string
	sidebar     *fakeSidebar
}

func newPollRig(t *testing.T) *pollRig {
	t.Helper()
	s, h, web, api := newState(t)
	web.Name, api.Name = "web", "api"
	h.project = web
	h.nodes = nil
	dir := t.TempDir()
	r := &pollRig{s: s, h: h, web: web, api: api, cards: t.TempDir(), procs: &fakeProcs{starts: map[int]string{}},
		panes: filepath.Join(dir, "panes.txt"), list: filepath.Join(dir, "claude-list.json"), own: "arbor", argv: map[int][]string{}}
	bin := filepath.Join(dir, "claude")
	script := "#!/bin/sh\ncase \"$1\" in\n  --version) echo '2.1.322 (Claude Code)' ;;\n  agents) cat " + r.list + " ;;\nesac\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	client := claudecode.New()
	client.Bin = bin
	s.EnableClaude(client)
	tmuxBin, err := filepath.Abs("../tmuxdesk/testdata/fake-tmux.sh")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_TMUX_PANES", r.panes)
	r.sessions = filepath.Join(dir, "sessions.txt") // list-sessions: every agent's session exists (write)
	t.Setenv("FAKE_TMUX_LIST", r.sessions)
	t.Setenv("FAKE_TMUX_LOG", filepath.Join(dir, "tmux.log"))
	t.Setenv("FAKE_TMUX_OWN", r.own)
	d := tmuxdesk.New()
	d.TmuxBin, d.ClaudeBin, d.Timeout = tmuxBin, bin, 5*time.Second
	d.Getenv = func(k string) string {
		switch k {
		case "TMUX":
			return "/tmp/fake-tmux,1,0"
		case "TMUX_PANE":
			return "%1"
		}
		return ""
	}
	d.ReadProcessTable = func(context.Context) (map[int]int, error) {
		parents := map[int]int{}
		for _, a := range r.agents {
			parent := 1
			for _, w := range a.wrappers {
				parents[w] = parent
				parent = w
			}
			parents[a.pid] = parent
		}
		return parents, nil
	}
	s.EnableDesk(d)
	r.sidebar = &fakeSidebar{}
	s.sidebar = r.sidebar
	s.SetOutsideOps(r.cards, r.procs.ps, nil)
	s.agents.launchArgv = func(pid int) ([]string, error) {
		if a, ok := r.argv[pid]; ok {
			return a, nil
		}
		return nil, os.ErrNotExist
	}
	return r
}

// add lists one more agent: its card, its pane and its process.
func (r *pollRig) add(t *testing.T, a pollAgent) {
	t.Helper()
	if a.status == "" {
		a.status = "idle"
	}
	r.agents = append(r.agents, a)
	start := "Fri Nov 13 04:21:" + strconv.Itoa(10+len(r.agents)) + " 2026"
	r.procs.starts[a.pid] = start
	text := `{"pid":` + strconv.Itoa(a.pid) + `,"sessionId":"` + a.sid + `","cwd":"` + a.cwd + `","procStart":"` + start +
		`","kind":"interactive","tmux":"` + a.session + `:@1.` + a.pane + `","status":"` + a.status + `"}`
	if err := os.WriteFile(filepath.Join(r.cards, strconv.Itoa(a.pid)+".json"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if a.args != nil {
		r.argv[a.pid] = a.args
	}
}

// write puts the listing and the panes where the stand-ins read them. A
// shown pane is listed in Arbor's own session, with Arbor's (empty) mark, and
// a stand-in pane takes its place in its own session.
func (r *pollRig) write(t *testing.T) {
	t.Helper()
	var list, panes []string
	panes = append(panes, "500\t"+r.own+"\t%1\t/\t") // Arbor's own pane
	stand := 600
	for _, a := range r.agents {
		list = append(list, `{"id":"`+a.id+`","sessionId":"`+a.sid+`","cwd":"`+a.cwd+`","kind":"interactive","state":"idle","name":"`+a.session+`","pid":`+strconv.Itoa(a.pid)+`}`)
		session, mark := a.session, a.mark
		if _, shown := r.shown[a.pane]; shown {
			session, mark = r.own, ""
			stand++
			panes = append(panes, strconv.Itoa(stand)+"\t"+a.session+"\t%"+strconv.Itoa(stand)+"\t"+a.cwd+"\t"+a.mark)
		}
		panePID := a.pid
		if len(a.wrappers) > 0 {
			panePID = a.wrappers[0]
		}
		line := strconv.Itoa(panePID) + "\t" + session + "\t" + a.pane + "\t" + a.cwd + "\t" + mark
		if a.flags != "" {
			line += "\t" + a.flags
		}
		panes = append(panes, line)
	}
	sessions := r.own + "\t1\t1\t1764000000\n"
	for _, a := range r.agents {
		sessions += a.session + "\t0\t1\t1764000000\n"
	}
	if err := os.WriteFile(r.sessions, []byte(sessions), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.list, []byte("["+strings.Join(list, ",")+"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.panes, []byte(strings.Join(panes, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.sidebar.origins = r.shown
}

// poll runs one whole poll and takes its answer in.
func (r *pollRig) poll(t *testing.T) ClaudePollMsg {
	t.Helper()
	r.write(t)
	cmd := r.s.pollNow()
	if cmd == nil {
		t.Fatal("no poll started")
	}
	msg, ok := cmd().(ClaudePollMsg)
	if !ok || msg.Err != nil {
		t.Fatalf("poll: %+v", msg.Err)
	}
	r.s.handlePoll(msg)
	return msg
}

// restartRow is the restart row of a listed session.
func (r *pollRig) restartRow(t *testing.T, id string) RestartRow {
	t.Helper()
	for _, x := range r.s.RestartRows() {
		if x.ListID == id {
			return x
		}
	}
	t.Fatalf("no restart row for %s in %+v", id, r.s.RestartRows())
	return RestartRow{}
}

// ---- change 1: the pane shown beside Arbor ----

// An agent Arbor did not start that is shown beside Arbor is in its own
// session for the outside check too: the record of it names that session, and
// :restart does not take it for an agent in Arbor's own session. An agent that
// really lives in Arbor's session still does.
func TestAShownOutsideAgentKeepsItsOwnSession(t *testing.T) {
	r := newPollRig(t)
	r.add(t, pollAgent{id: "term-s", sid: "conv-s", session: "web-reviewer", pane: "%35", pid: 4100, cwd: r.web.Path})
	r.add(t, pollAgent{id: "term-h", sid: "conv-h", session: r.own, pane: "%36", pid: 4101, cwd: r.web.Path})
	r.shown = map[string]string{"%35": "web-reviewer"}
	r.poll(t)
	o, ok := r.s.agents.Outside["term-s"]
	if !ok || o.TmuxSession != "web-reviewer" || o.Pane != "%35" {
		t.Fatalf("the shown agent's outside record = %+v (ok %v), want session web-reviewer", o, ok)
	}
	if row := r.restartRow(t, "term-s"); row.OwnHost || row.TmuxName != "web-reviewer" || !row.Outside {
		t.Errorf("the shown agent's restart row = %+v, want its own session and not Arbor's", row)
	}
	if h, ok := r.s.agents.Outside["term-h"]; !ok || h.TmuxSession != r.own {
		t.Errorf("the agent in Arbor's session = %+v (ok %v)", h, ok)
	}
	if row := r.restartRow(t, "term-h"); !row.OwnHost {
		t.Errorf("the agent in Arbor's own session is not OwnHost: %+v", row)
	}
	// Put back: the same answers.
	r.shown = nil
	r.poll(t)
	if o := r.s.agents.Outside["term-s"]; o.TmuxSession != "web-reviewer" {
		t.Errorf("after the put-back: %+v", o)
	}
	if row := r.restartRow(t, "term-s"); row.OwnHost {
		t.Errorf("after the put-back the row is OwnHost: %+v", row)
	}
}

// The mark of the shown pane's own session is the one the poll reports, not
// Arbor's.
func TestAShownPaneTakesItsOwnSessionsProjectMark(t *testing.T) {
	r := newPollRig(t)
	r.add(t, pollAgent{id: "term-s", sid: "conv-s", session: "web-reviewer", pane: "%35", pid: 4100, cwd: r.web.Path, mark: r.web.ID})
	r.shown = map[string]string{"%35": "web-reviewer"}
	msg := r.poll(t)
	if got := msg.Tmux.Projects["term-s"]; got != r.web.ID {
		t.Errorf("mark of the shown pane = %q, want %q", got, r.web.ID)
	}
	if got := msg.Tmux.Names["term-s"]; got != "web-reviewer" {
		t.Errorf("name of the shown pane = %q", got)
	}
}

// ---- change 3: an agent Arbor started that this run has no memory of ----

// composedPrompt writes the prompt file Arbor composes for an agent of a
// project (workspace BriefPromptPath), with the note of the role prompt it
// was made from when role is set, and returns its path.
func (r *pollRig) composedPrompt(t *testing.T, p workspace.Project, name, role string) string {
	t.Helper()
	ws := r.h.ws
	path := ws.BriefPromptPath(p.ID, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("You are a reviewer.\n\nThis project has a shared brief."), 0o600); err != nil {
		t.Fatal(err)
	}
	if role != "" {
		if err := os.MkdirAll(filepath.Dir(ws.RolePromptCopy("reviewer.md")), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ws.RolePath("reviewer.md"), []byte("---\nname: "+role+"\nkind: agent\nbackend: claudecode\nprompt_file: "+
			ws.RolePromptCopy("reviewer.md")+"\n---\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(ws.RolePromptCopy("reviewer.md"), []byte("You are a reviewer."), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".source", []byte(ws.RolePromptCopy("reviewer.md")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// launched is a claude command line with a prompt file and the flags Arbor passes.
func launched(prompt string) []string {
	return []string{"/usr/local/bin/claude", "--append-system-prompt-file", prompt, "--model", "opus", "--effort", "high",
		"--permission-mode", "acceptEdits", "--settings", "{}"}
}

// specialist adds "api-reviewer": an agent of api, started by an Arbor that
// had web open, as its marks say.
func (r *pollRig) specialist(t *testing.T, change func(a *pollAgent)) pollAgent {
	t.Helper()
	a := pollAgent{id: "term-r", sid: "conv-r", session: "api-reviewer", pane: "%40", pid: 4200, cwd: r.api.Path, mark: r.api.ID,
		args: launched(r.composedPrompt(t, r.api, "api-reviewer", "Reviewer"))}
	if change != nil {
		change(&a)
	}
	r.add(t, a)
	return a
}

// rowOf is the Agents row of a listed session.
func (r *pollRig) rowOf(t *testing.T, id string) Row {
	t.Helper()
	for _, row := range r.s.treeRows() {
		if row.Session != nil && row.Session.ID == id {
			return row
		}
	}
	t.Fatalf("no row for %s", id)
	return Row{}
}

// An agent of api whose start left both marks, with web open and no memory of
// it: not outside, and once api is open its tree entry carries what a record
// keeps (its pane and process, and what it was launched with).
func TestAnAgentWithArborsMarksIsArborsOwn(t *testing.T) {
	r := newPollRig(t)
	r.specialist(t, nil)
	r.poll(t)
	row := r.rowOf(t, "term-r")
	if row.Outside != nil || row.Mark != "" || row.ProjectID != r.api.ID {
		t.Fatalf("row = outside %+v mark %q project %q, want Arbor's own under api", row.Outside, row.Mark, row.ProjectID)
	}
	if rr := r.restartRow(t, "term-r"); rr.Outside || rr.OwnHost {
		t.Errorf("restart row = %+v", rr)
	}
	for _, e := range r.s.TreeEntries() {
		if e.ID == "term-r" {
			t.Errorf("an agent of api is an entry of web's tree: %+v", e)
		}
	}
	r.h.project = r.api // api is opened
	var got *TreeEntry
	for _, e := range r.s.TreeEntries() {
		if e.ID == "term-r" {
			got = &e
		}
	}
	if got == nil {
		t.Fatal("no tree entry for the agent once api is open")
	}
	want := TreeEntry{StartedHere: true, StartedPane: "%40", StartedPID: 4200, StartedModel: "opus", StartedDir: r.api.Path,
		StartedRole: "Reviewer", StartedEffort: "high", StartedPermission: "acceptEdits"}
	if got.Outside || !got.StartedHere || got.StartedPane != want.StartedPane || got.StartedPID != want.StartedPID ||
		got.StartedModel != want.StartedModel || got.StartedDir != want.StartedDir || got.StartedRole != want.StartedRole ||
		got.StartedEffort != want.StartedEffort || got.StartedPermission != want.StartedPermission || got.StartedSkip {
		t.Errorf("entry = %+v", *got)
	}
	if got.TmuxName != "api-reviewer" || got.Pane != "%40" || got.PID != 4200 || got.ProcStart == "" {
		t.Errorf("the process facts the record is matched by: %+v", *got)
	}
}

// Busy when first seen: recognised at once, since whether it works says
// nothing about whose it is (case "busy agent not recognised" in agent-tracking.md); idle and busy again, it stays
// recognised (the same process).
func TestARecognisedAgentStaysRecognisedWhileBusy(t *testing.T) {
	r := newPollRig(t)
	r.specialist(t, func(a *pollAgent) { a.status = "busy" })
	r.poll(t)
	if r.rowOf(t, "term-r").Outside != nil {
		t.Fatal("not recognised while busy")
	}
	r.agents = nil
	r.specialist(t, nil)
	r.poll(t)
	if r.rowOf(t, "term-r").Outside != nil {
		t.Fatal("not recognised once idle")
	}
	r.agents = nil
	r.specialist(t, func(a *pollAgent) { a.status = "busy" })
	r.poll(t)
	if r.rowOf(t, "term-r").Outside != nil {
		t.Error("a busy spell made the recognised agent outside again")
	}
}

// Each mark or check that does not hold leaves the agent outside, exactly as
// before.
func TestAnAgentStaysOutsideWhenAnyMarkOrCheckFails(t *testing.T) {
	cases := map[string]func(t *testing.T, r *pollRig, a *pollAgent){
		"no project mark and a prompt file outside the folder": func(t *testing.T, _ *pollRig, a *pollAgent) {
			a.mark = ""
			other := filepath.Join(t.TempDir(), "projects", "api", "prompts", "api-reviewer.md")
			if err := os.MkdirAll(filepath.Dir(other), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			a.args = launched(other)
		},
		"no project mark and another agent's prompt file": func(t *testing.T, r *pollRig, a *pollAgent) {
			a.mark, a.session = "", "api"
			a.args = launched(r.composedPrompt(t, r.api, "api-reviewer", ""))
		},
		"no project mark and no prompt file": func(_ *testing.T, _ *pollRig, a *pollAgent) {
			a.mark = ""
			a.args = []string{"/usr/local/bin/claude", "--name", "api-reviewer", "--model", "opus"}
		},
		"mark of an unknown project": func(_ *testing.T, _ *pollRig, a *pollAgent) { a.mark = "no-such-project" },
		"prompt file outside the folder": func(t *testing.T, _ *pollRig, a *pollAgent) {
			other := filepath.Join(t.TempDir(), "api-reviewer.md")
			if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			a.args = launched(other)
		},
		"prompt file of another project": func(t *testing.T, r *pollRig, a *pollAgent) {
			a.args = launched(r.composedPrompt(t, r.web, "api-reviewer", ""))
		},
		"prompt file linked out of the folder": func(t *testing.T, r *pollRig, a *pollAgent) {
			other := filepath.Join(t.TempDir(), "elsewhere.md")
			if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(filepath.Dir(r.h.ws.BriefPromptPath(r.api.ID, "x")), "linked.md")
			if err := os.Symlink(other, link); err != nil {
				t.Fatal(err)
			}
			a.args = launched(link)
		},
		"a dot-dot in the prompt path": func(t *testing.T, r *pollRig, a *pollAgent) {
			p := r.h.ws.BriefPromptPath(r.api.ID, "api-reviewer")
			a.args = launched(filepath.Dir(p) + "/../prompts/" + filepath.Base(p))
		},
		"no prompt file": func(_ *testing.T, _ *pollRig, a *pollAgent) {
			a.args = []string{"/usr/local/bin/claude", "--model", "opus"}
		},
		"Arbor's own session": func(_ *testing.T, r *pollRig, a *pollAgent) { a.session = r.own },
		"the prompt file named twice": func(t *testing.T, r *pollRig, a *pollAgent) {
			other := filepath.Join(t.TempDir(), "other.md")
			if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			own := r.h.ws.BriefPromptPath(r.api.ID, "api-reviewer")
			a.args = append([]string{"/usr/local/bin/claude", "--append-system-prompt-file=" + other}, launched(own)[1:]...)
		},
		"another agent's prompt file of the folder": func(t *testing.T, r *pollRig, a *pollAgent) {
			// A session "api" must not take "api-reviewer"'s prompt for its own.
			a.session = "api"
			a.args = launched(r.composedPrompt(t, r.api, "api-reviewer", ""))
		},
		"the team file names another identity": func(t *testing.T, r *pollRig, _ *pollAgent) {
			if err := r.h.ws.SaveTeamNotes(r.api.ID, workspace.TeamNotes{"api-reviewer": {Role: "Builder"}}); err != nil {
				t.Fatal(err)
			}
		},
		"the team file names an identity the prompt does not have": func(t *testing.T, r *pollRig, a *pollAgent) {
			a.args = launched(r.composedPrompt(t, r.api, "api-reviewer", ""))
			if err := os.Remove(r.h.ws.BriefPromptPath(r.api.ID, "api-reviewer") + ".source"); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := r.h.ws.SaveTeamNotes(r.api.ID, workspace.TeamNotes{"api-reviewer": {Role: "Reviewer"}}); err != nil {
				t.Fatal(err)
			}
		},
		"the prompt's note names no role's copy": func(t *testing.T, r *pollRig, _ *pollAgent) {
			own := r.h.ws.BriefPromptPath(r.api.ID, "api-reviewer")
			mine := filepath.Join(t.TempDir(), "my-identity.md")
			if err := os.WriteFile(mine, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(own+".source", []byte(mine), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r := newPollRig(t)
			r.specialist(t, func(a *pollAgent) { change(t, r, a) })
			r.poll(t)
			if w := r.s.whoIs(sessionOf(t, r.s, "term-r")); w.origin == tracking.ByMarks || w.marks != nil {
				t.Errorf("recognised: %+v, marks %+v", w, r.s.agents.Recognised["term-r"])
			}
			if row := r.rowOf(t, "term-r"); row.Outside == nil {
				t.Errorf("not outside: %+v", row)
			}
			r.h.project = r.api
			for _, e := range r.s.TreeEntries() {
				if e.ID == "term-r" && (e.StartedHere || !e.Outside) {
					t.Errorf("tree entry %+v", e)
				}
			}
		})
	}
}

// A second terminal process in the agent's conversation (a hand copy that
// is not listed): which of the two is Arbor's can't be told, so neither is
// recognised by its marks (a background claude -p does not count: case "busy agent not
// recognised" in agent-tracking.md, TestAnAgentWithABackgroundTaskIsRecognisedByItsMarks).
func TestASecondTerminalProcessInItsConversationIsNotRecognised(t *testing.T) {
	r := newPollRig(t)
	r.specialist(t, func(a *pollAgent) {
		r.procs.starts[4300] = "Fri Nov 13 06:00:00 2026"
		text := `{"pid":4300,"sessionId":"conv-r","cwd":"` + r.api.Path + `","procStart":"Fri Nov 13 06:00:00 2026","kind":"interactive","status":"idle"}`
		if err := os.WriteFile(filepath.Join(r.cards, "4300.json"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	})
	for i := 0; i < 3; i++ {
		r.poll(t)
	}
	if _, ok := r.s.agents.Recognised["term-r"]; ok {
		t.Errorf("recognised with a second terminal process in its conversation: %+v", r.s.agents.Recognised["term-r"])
	}
}

// The same agent shown beside Arbor is still recognised: its own session's
// mark is read from the stand-in pane, and it is not in Arbor's session.
func TestARecognisedAgentShownBesideArborStaysArborsOwn(t *testing.T) {
	r := newPollRig(t)
	r.specialist(t, nil)
	r.shown = map[string]string{"%40": "api-reviewer"}
	r.poll(t)
	if row := r.rowOf(t, "term-r"); row.Outside != nil {
		t.Errorf("shown beside Arbor it is outside: %+v", row.Outside)
	}
}

// A prompt of position lines only (no identity) is fine, and so is a session
// that tmux gave a clash suffix: Arbor composed its prompt under the name it
// asked for.
func TestAnAgentWithNoIdentityOrAClashSuffixIsRecognised(t *testing.T) {
	r := newPollRig(t)
	r.specialist(t, func(a *pollAgent) {
		a.session = "api-reviewer-2"
		a.args = launched(r.composedPrompt(t, r.api, "api-reviewer", ""))
		_ = os.Remove(r.h.ws.BriefPromptPath(r.api.ID, "api-reviewer") + ".source")
	})
	r.poll(t)
	rec, ok := r.s.agents.Recognised["term-r"]
	if !ok || rec.Role != "" || rec.Session != "api-reviewer-2" {
		t.Fatalf("recognised = %+v (ok %v)", rec, ok)
	}
	if row := r.rowOf(t, "term-r"); row.Outside != nil {
		t.Errorf("outside: %+v", row.Outside)
	}
}
