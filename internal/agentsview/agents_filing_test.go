package agentsview

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests are about "file under another project" (the m key): an agent
// that works in a folder of no project is moved under a project of the owner's
// choice, the choice is saved and survives a restart and a /clear, "back to
// automatic" undoes it, and an agent Arbor started refuses.

// filingRig is a State with two projects, alpha (open) and beta, and one agent
// the owner started in tmux in a folder of no project.
type filingRig struct {
	s     *State
	h     *fakeHost
	alpha workspace.Project
	beta  workspace.Project
	other string // the folder the outside agent works in

	recognised map[string]recognisedAgent // the marks the poll read, by list id
}

func newFilingRig(t *testing.T) *filingRig {
	t.Helper()
	s, h, alpha, beta := newState(t)
	other, err := workspace.CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []workspace.Project{alpha, beta} { // the fixture names its projects only on its own copies
		if err := h.ws.RenameProject(p.ID, p.Name); err != nil {
			t.Fatal(err)
		}
	}
	s.agents.OtherOpen = true
	return &filingRig{s: s, h: h, alpha: alpha, beta: beta, other: other}
}

// outsideSession is the agent the owner started: id is the list id (it
// changes on /clear), tmux the tmux session it lives in.
func (r *filingRig) outsideSession(id, tmux string) claudecode.Session {
	return claudecode.Session{ID: id, SessionID: id, Name: tmux, Cwd: r.other, Kind: claudecode.KindInteractive, PID: 4242, State: claudecode.StateIdle, Started: time.Now()}
}

// poll feeds the State one poll that lists these sessions, each in the tmux
// session named by tmux[id] and (when outside[id] is set) found by the
// adoption. live is the set of tmux sessions that exist.
func (r *filingRig) poll(s *State, sessions []claudecode.Session, tmux map[string]string, live ...string) {
	ws := r.h.ws
	msg := ClaudePollMsg{
		Sessions: sessions, Groups: groupSessions(ws, sessions), Projects: projectsByID(ws), At: time.Now(),
		Outside: map[string]OutsideSession{},
		Tmux:    tmuxResult{Ok: true, Names: tmux, Panes: map[string]string{}, PanePIDs: map[string]int{}, Live: map[string]bool{}},
	}
	// The listed claude started at procA (its card says so) below the shell
	// that is its pane's first process (900, started at S900), on tmux
	// server srv.
	msg.Recognised, msg.Starts, msg.PaneStarts = r.recognised, map[string]string{}, map[int]string{900: "S900"}
	msg.Tmux.Server, msg.Tmux.ServerRead = "srv", true
	for _, sess := range sessions {
		msg.Starts[sess.ID] = procA
	}
	for _, name := range live {
		msg.Tmux.Live[name] = true
	}
	for _, sess := range sessions {
		if name := tmux[sess.ID]; name != "" {
			msg.Tmux.Panes[sess.ID], msg.Tmux.PanePIDs[sess.ID] = "%1", 900
			msg.Outside[sess.ID] = OutsideSession{PID: sess.PID, ProcStart: procA, SessionID: sess.SessionID, Cwd: sess.Cwd, TmuxSession: name, Pane: "%1", PanePID: 900}
		}
	}
	s.handlePoll(msg)
}

// projectOf is the project id of the row of a session, "" for Other, "?" when
// it has no row.
func projectOf(s *State, key string) string {
	for _, row := range s.AgentRows() {
		if row.Key == key {
			return row.ProjectID
		}
	}
	return "?"
}

// pick presses m on the agent and picks the line with this name.
func pick(t *testing.T, s *State, key, line string) {
	t.Helper()
	s.PointAgentsAt(key)
	s.BeginFiling()
	p := s.agents.FilePicker
	if p == nil {
		t.Fatalf("m opened no list: %q", s.host.Notice())
	}
	for i, c := range p.Choices {
		if c.Name == line {
			p.Cursor = i
			s.FilingKey(tea.KeyMsg{Type: tea.KeyEnter})
			return
		}
	}
	t.Fatalf("no line %q in %+v", line, p.Choices)
}

func TestMFilesAnOtherAgentUnderTheChosenProjectAndItSurvivesARestart(t *testing.T) {
	r := newFilingRig(t)
	list := []claudecode.Session{r.outsideSession("term-1", "scratch")}
	names := map[string]string{"term-1": "scratch"}
	r.poll(r.s, list, names, "scratch")
	if got := projectOf(r.s, "claude:term-1"); got != "" {
		t.Fatalf("before m the agent is under %q, want Other", got)
	}

	pick(t, r.s, "claude:term-1", "beta")
	if got := projectOf(r.s, "claude:term-1"); got != r.beta.ID {
		t.Fatalf("after m the agent is under %q, want beta", got)
	}
	if n := r.h.notice; !strings.Contains(n, "beta") {
		t.Errorf("notice = %q", n)
	}
	// its own folder is told, dim, in its summary
	var row Row
	for _, rr := range r.s.AgentRows() {
		if rr.Key == "claude:term-1" {
			row = rr
		}
	}
	if w := r.s.WorksIn(row); !strings.HasSuffix(w, r.other) || !strings.HasPrefix(w, "works in ") {
		t.Errorf("WorksIn = %q", w)
	}
	// the choice is a file in Arbor's home, by tmux session name
	saved, err := r.h.ws.AgentFilings()
	if err != nil || saved["scratch"].ProjectID != r.beta.ID {
		t.Fatalf("saved = %+v %v", saved, err)
	}

	// Arbor restarts: a new State on the same home reads the file on its first poll
	again := &State{}
	again.Start(r.h)
	again.agents.OtherOpen = true
	r.poll(again, list, names, "scratch")
	if got := projectOf(again, "claude:term-1"); got != r.beta.ID {
		t.Fatalf("after a restart the agent is under %q, want beta", got)
	}
	// the Tree sees it only in the project it was filed under
	r.h.project = r.beta
	found := false
	for _, e := range again.TreeEntries() {
		found = found || e.ID == "term-1"
	}
	if !found {
		t.Error("beta's tree has no entry for the agent filed under beta")
	}
}

func TestBackToAutomaticRestoresTheFolderGrouping(t *testing.T) {
	r := newFilingRig(t)
	list := []claudecode.Session{r.outsideSession("term-1", "scratch")}
	r.poll(r.s, list, map[string]string{"term-1": "scratch"}, "scratch")
	pick(t, r.s, "claude:term-1", "beta")

	r.s.PointAgentsAt("claude:term-1")
	r.s.BeginFiling()
	last := r.s.agents.FilePicker.Choices[len(r.s.agents.FilePicker.Choices)-1]
	if last.Name != "Back to automatic" {
		t.Fatalf("a filed agent's list must end with the way back, got %+v", r.s.agents.FilePicker.Choices)
	}
	r.s.agents.FilePicker = nil
	pick(t, r.s, "claude:term-1", "Back to automatic")
	if got := projectOf(r.s, "claude:term-1"); got != "" {
		t.Fatalf("back to automatic: under %q, want Other", got)
	}
	if saved, _ := r.h.ws.AgentFilings(); len(saved) != 0 {
		t.Errorf("the saved choice must be gone: %+v", saved)
	}
	// and it stays automatic through a poll
	r.poll(r.s, []claudecode.Session{r.outsideSession("term-1", "scratch")}, map[string]string{"term-1": "scratch"}, "scratch")
	if got := projectOf(r.s, "claude:term-1"); got != "" {
		t.Errorf("a poll put it back under %q", got)
	}
}

func TestAClearKeepsTheFiling(t *testing.T) {
	r := newFilingRig(t)
	names := map[string]string{"term-1": "scratch"}
	r.poll(r.s, []claudecode.Session{r.outsideSession("term-1", "scratch")}, names, "scratch")
	pick(t, r.s, "claude:term-1", "beta")

	// /clear: a new conversation id, so a new list id and row key; the tmux session is the same
	cleared := r.outsideSession("term-2", "scratch")
	r.poll(r.s, []claudecode.Session{cleared}, map[string]string{"term-2": "scratch"}, "scratch")
	if got := projectOf(r.s, "claude:term-2"); got != r.beta.ID {
		t.Fatalf("after /clear the agent is under %q, want beta", got)
	}
}

func TestAGoneAgentsFilingIsCleanedUpButAnotherProjectsStays(t *testing.T) {
	r := newFilingRig(t)
	list := []claudecode.Session{r.outsideSession("term-1", "scratch"), r.outsideSession("term-9", "other-tmux")}
	names := map[string]string{"term-1": "scratch", "term-9": "other-tmux"}
	r.poll(r.s, list, names, "scratch", "other-tmux")
	pick(t, r.s, "claude:term-1", "beta")
	pick(t, r.s, "claude:term-9", "beta")

	// the tmux session "scratch" ends; the other one lives on
	r.s.agents.Filings["scratch"] = workspace.AgentFiling{ProjectID: r.beta.ID, At: time.Now().Add(-time.Hour)}
	r.poll(r.s, []claudecode.Session{r.outsideSession("term-9", "other-tmux")}, map[string]string{"term-9": "other-tmux"}, "other-tmux")
	saved, _ := r.h.ws.AgentFilings()
	if _, still := saved["scratch"]; still {
		t.Errorf("the gone agent's filing is still saved: %+v", saved)
	}
	if saved["other-tmux"].ProjectID != r.beta.ID {
		t.Errorf("a live agent's filing was lost: %+v", saved)
	}
}

func TestAFilingToARemovedProjectIsDroppedAndTheAgentGoesByItsFolder(t *testing.T) {
	r := newFilingRig(t)
	list := []claudecode.Session{r.outsideSession("term-1", "scratch")}
	names := map[string]string{"term-1": "scratch"}
	r.poll(r.s, list, names, "scratch")
	pick(t, r.s, "claude:term-1", "beta")
	if err := r.h.ws.RemoveProject(r.beta.ID); err != nil {
		t.Fatal(err)
	}
	r.poll(r.s, list, names, "scratch")
	if got := projectOf(r.s, "claude:term-1"); got != "" {
		t.Errorf("a filing to a project that is not listed must not hold: under %q", got)
	}
	if saved, _ := r.h.ws.AgentFilings(); len(saved) != 0 {
		t.Errorf("the dead filing is still saved: %+v", saved)
	}
}

func TestMWorksOnAnAgentArborStarted(t *testing.T) {
	r := newFilingRig(t)
	own := r.outsideSession("term-own", "ours")
	r.poll(r.s, []claudecode.Session{own}, map[string]string{"term-own": "ours"}, "ours")
	// its saved node says Arbor started it (not an adopted one)
	r.h.nodes = map[string]*tree.Node{"term-own": {ID: "1.1", Process: tree.Process{TmuxSession: "ours"}}}
	r.s.agents.Started = map[string]StartedAgent{"ours": {At: time.Now()}}
	pick(t, r.s, "claude:term-own", "beta")
	if got := projectOf(r.s, "claude:term-own"); got != r.beta.ID {
		t.Errorf("under %q, want beta", got)
	}
}

func TestMRefusesWhereThereIsNothingToFile(t *testing.T) {
	r := newFilingRig(t)
	r.poll(r.s, []claudecode.Session{r.outsideSession("term-1", "scratch")}, map[string]string{"term-1": "scratch"}, "scratch")
	for _, key := range []string{"head:", "head:" + r.alpha.ID} {
		r.s.PointAgentsAt(key)
		r.h.notice = ""
		r.s.BeginFiling()
		if r.s.FilingOpen() || r.h.notice == "" {
			t.Errorf("on %q: open %v, notice %q", key, r.s.FilingOpen(), r.h.notice)
		}
	}
	// one of the owner's own terminals (not in tmux) has no tmux session to file by
	term := r.outsideSession("term-t", "")
	r.poll(r.s, []claudecode.Session{term}, map[string]string{}, "")
	r.s.PointAgentsAt("claude:term-t")
	r.h.notice = ""
	r.s.BeginFiling()
	if r.s.FilingOpen() || r.h.notice == "" {
		t.Errorf("on a terminal: open %v, notice %q", r.s.FilingOpen(), r.h.notice)
	}
}

func TestTheListOffersTheProjectsOpenFirstAndEscCancels(t *testing.T) {
	r := newFilingRig(t)
	r.poll(r.s, []claudecode.Session{r.outsideSession("term-1", "scratch")}, map[string]string{"term-1": "scratch"}, "scratch")
	r.s.PointAgentsAt("claude:term-1")
	r.s.BeginFiling()
	p := r.s.agents.FilePicker
	if p == nil || len(p.Choices) != 2 || p.Choices[0].Name != "alpha" || p.Choices[1].Name != "beta" {
		t.Fatalf("list = %+v, want the open project first and no Personal and no way back", p)
	}
	if v := r.s.FilingView(); v.Title == "" || len(v.Choices) != 2 {
		t.Errorf("view = %+v", v)
	}
	r.s.FilingKey(tea.KeyMsg{Type: tea.KeyEsc})
	if r.s.FilingOpen() {
		t.Fatal("Esc did not close the list")
	}
	if got := projectOf(r.s, "claude:term-1"); got != "" {
		t.Errorf("Esc moved the agent to %q", got)
	}
	if saved, _ := r.h.ws.AgentFilings(); len(saved) != 0 {
		t.Errorf("Esc saved %+v", saved)
	}
}

func TestACodexAgentCanBeFiledToo(t *testing.T) {
	r := newFilingRig(t)
	r.s.handlePoll(ClaudePollMsg{
		Sessions: nil, Projects: projectsByID(r.h.ws), At: time.Now(),
		Tmux:  tmuxResult{Ok: true, Live: map[string]bool{"cx": true}},
		Codex: CodexResult{Ok: true, Panes: []CodexPane{{Name: "cx", State: CodexIdle, Path: r.other}}},
	})
	if got := projectOf(r.s, "codex:cx"); got != "" {
		t.Fatalf("before m the Codex agent is under %q, want Other", got)
	}
	pick(t, r.s, "codex:cx", "beta")
	if got := projectOf(r.s, "codex:cx"); got != r.beta.ID {
		t.Fatalf("after m the Codex agent is under %q, want beta", got)
	}
	// and it is still there after the next poll
	r.s.handlePoll(ClaudePollMsg{
		Projects: projectsByID(r.h.ws), At: time.Now(),
		Tmux:  tmuxResult{Ok: true, Live: map[string]bool{"cx": true}},
		Codex: CodexResult{Ok: true, Panes: []CodexPane{{Name: "cx", State: CodexIdle, Path: r.other}}},
	})
	if got := projectOf(r.s, "codex:cx"); got != r.beta.ID {
		t.Errorf("after a poll the Codex agent is under %q", got)
	}
}
