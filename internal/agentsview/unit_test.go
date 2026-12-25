package agentsview

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/ui"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests give the Agents view a fake Host: no Model, no program, no
// terminal. They check the view's own rules. The tests in internal/app run the
// same view inside the whole program.

// fakeHost is the shell as the Agents view sees it. Methods the tests don't
// need do nothing.
type fakeHost struct {
	resolved    tmuxdesk.StartOptions // what ResolveAgentStart answers
	resolveBad  string                // the problem ResolveAgentStart reports ("" for none)
	agentModel  *string               // the agent model setting; nil means sonnet
	defaultSkip bool                  // the default_permissions=skip setting
	ws          *workspace.Workspace
	project     workspace.Project
	tree        *tree.Manager
	notice      string
	view        common.ViewKind
	logs        []string
	logProjects []string              // the project id of each LogEventIn line
	home        string                // the user's home folder; "" in most tests
	nodes       map[string]*tree.Node // ClaudeNodeFor, by session list id
	stages      []PromptStage         // every question OpenClaudePrompt opened
	team        bool                  // the Team file setting (off unless a test turns it on)
	summary     llm.Provider          // what SummaryProvider gives; nil is no model
	others      []ProjectTree         // the other projects' trees ProjectTrees lists after the open one
}

func (h *fakeHost) Notice() string                  { return h.notice }
func (h *fakeHost) SetNotice(text string)           { h.notice = text }
func (h *fakeHost) Workspace() *workspace.Workspace { return h.ws }
func (h *fakeHost) Project() workspace.Project      { return h.project }
func (h *fakeHost) ProjectName() string             { return h.project.Name }
func (h *fakeHost) UserHome() string                { return h.home }
func (h *fakeHost) View() common.ViewKind           { return h.view }
func (h *fakeHost) LogEvent(text string) error      { h.logs = append(h.logs, text); return nil }
func (h *fakeHost) LogEventIn(project, text string) error {
	h.logProjects = append(h.logProjects, project)
	return h.LogEvent(text)
}
func (h *fakeHost) ShowView(v common.ViewKind) { h.view = v }

func (h *fakeHost) PollSetting() (time.Duration, bool) { return 0, false }
func (h *fakeHost) TeamSetting() bool                  { return h.team }
func (h *fakeHost) SummaryProvider() (llm.Provider, error) {
	if h.summary == nil {
		return nil, errors.New("no model in this test")
	}
	return h.summary, nil
}
func (h *fakeHost) QuietSetting() (time.Duration, bool) { return 0, false }

func (h *fakeHost) Tree() *tree.Manager                { return h.tree }
func (h *fakeHost) ClaudeNodeFor(id string) *tree.Node { return h.nodes[id] }
func (h *fakeHost) OpenNode(string)                    {}
func (h *fakeHost) Persist()                           {}
func (h *fakeHost) RefreshChat()                       {}
func (h *fakeHost) SyncNodes(time.Time)                {}

// The fake holds one project's tree: the open one's.
func (h *fakeHost) ProjectTrees() []ProjectTree {
	if h.tree == nil {
		return nil
	}
	return append([]ProjectTree{{ID: h.project.ID, Tree: h.tree}}, h.others...)
}
func (h *fakeHost) ClaudeNodeIn(projectID, id string) *tree.Node {
	if projectID != h.project.ID {
		return nil
	}
	return h.nodes[id]
}
func (h *fakeHost) InProject(projectID string, fn func(*tree.Manager, func())) string {
	if projectID != h.project.ID || h.tree == nil {
		return "not the fake's project"
	}
	fn(h.tree, h.Persist)
	return ""
}
func (h *fakeHost) OpenClaudePrompt(st PromptStage, _ string) tea.Cmd {
	h.stages = append(h.stages, st)
	return nil
}
func (h *fakeHost) CloseClaudePrompt()                           {}
func (h *fakeHost) EditFile(string, func(error) tea.Msg) tea.Cmd { return nil }
func (h *fakeHost) StartTimeout() time.Duration                  { return 20 * time.Second }
func (h *fakeHost) StartFailure(what string, err error) string {
	return "Could not start the " + what + ": " + err.Error()
}
func (h *fakeHost) DefaultSkipSetting() bool { return h.defaultSkip }

func (h *fakeHost) AgentModelSetting() string {
	if h.agentModel != nil {
		return *h.agentModel
	}
	return "sonnet"
}
func (h *fakeHost) CheckAgentStart(string) (tmuxdesk.StartOptions, string) {
	return tmuxdesk.StartOptions{}, ""
}
func (h *fakeHost) ResolveAgentStart(string) (tmuxdesk.StartOptions, string) {
	return h.resolved, h.resolveBad
}
func (h *fakeHost) CheckAgentStartOn(string, string) (tmuxdesk.StartOptions, string) {
	return tmuxdesk.StartOptions{}, ""
}
func (h *fakeHost) ResolveAgentStartOn(_, program string) (tmuxdesk.StartOptions, string) {
	o := h.resolved
	if programs.ByProgram(o.Program).ID != program {
		o.Program = pickerWord(programs.ByID(program))
	}
	return o, h.resolveBad
}
func (h *fakeHost) OverlayMotion(tea.KeyMsg, []string, *int, func() tea.Cmd) (tea.Cmd, bool) {
	return nil, false
}

func (h *fakeHost) AddProject(string) bool { return false }

func (h *fakeHost) BeginReview() tea.Cmd                 { return nil }
func (h *fakeHost) IsLinkedWorktree(string) bool         { return false }
func (h *fakeHost) ReviewVerdict() (ReviewVerdict, bool) { return ReviewVerdict{}, false }

// newState builds a State on a fake host with two projects, "alpha" (open)
// and "beta", in a real workspace under a temporary folder.
func newState(t *testing.T) (*State, *fakeHost, workspace.Project, workspace.Project) {
	t.Helper()
	ws := workspace.Open(t.TempDir())
	dir := func() string {
		p, err := workspace.CanonicalPath(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	alpha, err := ws.AddProject(dir())
	if err != nil {
		t.Fatal(err)
	}
	beta, err := ws.AddProject(dir())
	if err != nil {
		t.Fatal(err)
	}
	alpha.Name, beta.Name = "alpha", "beta"
	h := &fakeHost{ws: ws, project: alpha, tree: tree.NewManager("root"), view: common.ViewAgents}
	s := &State{}
	s.Start(h)
	return s, h, alpha, beta
}

// fixtureKind marks the sessions session() makes: place puts each of them in
// its own tmux session, as an agent Arbor started would be.
const fixtureKind claudecode.SessionKind = "fixture-in-tmux"

// session is a Claude session (an agent in tmux, once placed) in a project.
func session(id string, state claudecode.State) claudecode.Session {
	return claudecode.Session{ID: id, Name: id, Kind: fixtureKind, State: state, Started: time.Now()}
}

// place lists the sessions and says which project each belongs to.
func place(s *State, groups map[string]workspace.Project, sessions ...claudecode.Session) {
	a := &s.agents
	a.Sessions = sessions
	for _, ses := range sessions {
		if ses.Kind == fixtureKind {
			if a.TmuxNames == nil {
				a.TmuxNames = map[string]string{}
			}
			if _, ok := a.TmuxNames[ses.ID]; !ok {
				a.TmuxNames[ses.ID] = ses.Name
			}
		}
	}
	a.Groups = map[string]SessionGroup{}
	for id, p := range groups {
		a.Groups[id] = SessionGroup{ProjectID: p.ID, ProjectName: p.Name, Found: true}
	}
	a.Polled = true
}

// rowWith is the drawn part of a row with its warning and faint flags set.
func rowWith(warn, dim bool) ui.AgentRow { return ui.AgentRow{Warn: warn, Dim: dim} }

func headings(rows []Row) []string {
	var out []string
	for _, r := range rows {
		if r.Head {
			out = append(out, r.Name)
		}
	}
	return out
}

func TestRowsGroupedUnderProjectHeadings(t *testing.T) {
	s, _, alpha, beta := newState(t)
	place(s, map[string]workspace.Project{"a1": alpha, "b1": beta},
		session("a1", claudecode.StateWorking), session("b1", claudecode.StateNeedsYou), session("o1", claudecode.StateIdle))
	rows := s.AgentRows()
	got := headings(rows)
	want := []string{"alpha", "beta", "Other"} // by name; the window's own project (alpha) has no "This project: " and no place of its own
	if len(got) < len(want) {
		t.Fatalf("headings = %q, want %q first", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("heading %d = %q, want %q", i, got[i], w)
		}
	}
	// beta's heading summarises its one agent and its worst state.
	for _, r := range rows {
		if r.Head && r.Name == "beta" && !strings.Contains(r.Summary, "needs you") {
			t.Errorf("beta heading summary = %q, want it to say needs you", r.Summary)
		}
	}
}

func TestFoldHidesRowsAndTogglesBack(t *testing.T) {
	s, _, alpha, beta := newState(t)
	place(s, map[string]workspace.Project{"a1": alpha, "b1": beta}, session("a1", claudecode.StateWorking), session("b1", claudecode.StateWorking))
	// put the cursor on beta's agent, then fold it from there
	for i, r := range s.AgentRows() {
		if r.Session != nil && r.Session.ID == "b1" {
			s.agents.Cursor, s.agents.CursorKey = i, r.Key
		}
	}
	s.Fold("c")
	if !s.agents.Folded[beta.ID] {
		t.Fatal("beta should be folded")
	}
	for _, r := range s.AgentRows() {
		if r.Session != nil && r.Session.ID == "b1" {
			t.Error("a folded project still lists its agent")
		}
	}
	if row, ok := s.CursorRow(); !ok || !row.Head || row.ProjectID != beta.ID {
		t.Errorf("cursor should sit on beta's heading after folding, got %+v", row)
	}
	s.Fold("a") // toggles it open again
	if s.agents.Folded[beta.ID] {
		t.Error("a should open a folded project")
	}
}

func TestStateRanksIncludingQuiet(t *testing.T) {
	cases := []struct {
		name string
		row  Row
		want agentRank
	}{
		{"needs you", Row{Rank: RankWorking, AgentRow: rowWith(true, false)}, RankNeedsYou},
		{"quiet keeps its rank", Row{Rank: RankQuiet, AgentRow: rowWith(true, false)}, RankQuiet},
		{"a faint terminal is idle", Row{Rank: RankNeedsYou, AgentRow: rowWith(false, true)}, RankIdle},
		{"a running node counts as working", Row{NodeID: "n1", Rank: RankOther}, RankWorking},
		{"otherwise its own rank", Row{Rank: RankIdle}, RankIdle},
	}
	for _, c := range cases {
		if got := effectiveRank(c.row); got != c.want {
			t.Errorf("%s: rank = %v, want %v", c.name, got, c.want)
		}
	}
	rows := []Row{{Rank: RankIdle}, {Rank: RankQuiet, AgentRow: rowWith(true, false)}, {Rank: RankWorking}}
	if got := worstRank(rows); got != RankQuiet {
		t.Errorf("worst rank = %v, want quiet", got)
	}
	words := map[agentRank]string{RankNeedsYou: "needs you", RankQuiet: "quiet", RankWorking: "working", RankIdle: "idle", RankOther: "finished"}
	for rank, w := range words {
		if got := rankWords(rank); got != w {
			t.Errorf("rankWords(%v) = %q, want %q", rank, got, w)
		}
	}
}

func TestNotificationDiff(t *testing.T) {
	prev := common.AgentSet{
		"a": {Name: "alpha", Tmux: "alpha", State: claudecode.StateWorking},
		"b": {Name: "bravo", Tmux: "bravo", State: claudecode.StateWorking},
		"c": {Name: "charlie", Tmux: "charlie", State: claudecode.StateWorking},
	}
	next := common.AgentSet{
		"a": {Name: "alpha", Tmux: "alpha", State: claudecode.StateNeedsYou},
		"b": {Name: "bravo", Tmux: "bravo", State: claudecode.StateDone},
		// c is gone from the list
	}
	kinds := map[string]common.EventKind{}
	for _, ev := range DiffAgents(prev, next) {
		kinds[ev.Name] = ev.Kind
	}
	want := map[string]common.EventKind{"alpha": common.EventNeedsYou, "bravo": common.EventFinished, "charlie": common.EventEnded}
	for name, k := range want {
		if kinds[name] != k {
			t.Errorf("%s: event kind = %v, want %v", name, kinds[name], k)
		}
	}
	// Seeing the same thing again says nothing.
	if evs := DiffAgents(next, next); len(evs) != 0 {
		t.Errorf("an unchanged poll gave %d events", len(evs))
	}
}

func TestHistoryWritesOneRecordPerLife(t *testing.T) {
	s, _, _, _ := newState(t)
	s.history.Known = map[string]agentFacts{"worker": {Name: "worker", ProjectName: "alpha", Background: true, SessionID: "s1"}}
	finished := []common.AgentEvent{{Kind: common.EventFinished, Name: "worker", Tmux: "worker"}}
	s.HistoryListener(finished)
	if len(s.history.Pending) != 1 {
		t.Fatalf("finishing should queue one record, got %d", len(s.history.Pending))
	}
	// The same life ending again (stopped after finishing) adds nothing.
	s.HistoryListener([]common.AgentEvent{{Kind: common.EventEnded, Name: "worker", Tmux: "worker"}})
	s.HistoryListener(finished)
	if len(s.history.Pending) != 1 {
		t.Errorf("a second event of the same life queued %d records, want 1", len(s.history.Pending))
	}
	// One of the owner's own terminals gets no record at all.
	s.history.Known["term"] = agentFacts{Name: "term", ProjectName: "alpha", Background: false}
	s.HistoryListener([]common.AgentEvent{{Kind: common.EventFinished, Name: "term"}})
	if len(s.history.Pending) != 1 {
		t.Errorf("a terminal session got a record (%d queued)", len(s.history.Pending))
	}
}

// A failure is recorded as failed even when the agent is no longer listed
// by the time the facts are read: the event itself says it failed.
func TestHistoryRecordsAFailureOfAnAgentNoLongerListed(t *testing.T) {
	s, _, _, _ := newState(t)
	s.history.Known = map[string]agentFacts{"worker": {Name: "worker", ProjectName: "alpha", Background: true, SessionID: "s1"}}
	s.HistoryListener([]common.AgentEvent{{Kind: common.EventFailed, Name: "worker", Tmux: "worker"}})
	if len(s.history.Pending) != 1 || !s.history.Recorded["worker"] || len(s.history.Ends) != 0 {
		t.Errorf("%d records queued, waiting ends %+v; want the record written at once, not a vanish to wait for", len(s.history.Pending), s.history.Ends)
	}
}

func TestRegistrationOrderAndOneEmitPerPoll(t *testing.T) {
	s, _, _, _ := newState(t)
	if len(s.onAgentEvents) != 3 {
		t.Fatalf("%d listeners, want notify, history and the hooks", len(s.onAgentEvents))
	}
	var order []string
	s.onAgentEvents = []common.AgentListener{
		func([]common.AgentEvent) { order = append(order, "first") },
		func([]common.AgentEvent) { order = append(order, "second") },
	}
	s.EmitAgentEvents(nil) // nothing happened: nobody is told
	if len(order) != 0 {
		t.Errorf("an empty poll told %v", order)
	}
	s.EmitAgentEvents([]common.AgentEvent{{Kind: common.EventOther, Text: "x"}})
	if strings.Join(order, ",") != "first,second" {
		t.Errorf("listeners were told in the order %v", order)
	}
}

// A paused branch's row shows the name it ran under (its tmux session), as
// its row did while it ran, not its record's title ("branch: " and its task).
func TestPausedBranchRowShowsItsRunningName(t *testing.T) {
	tm := tree.NewManager("Root")
	n, err := tm.AddAgentNode(tree.RootID, "branch: fix the loader", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.BranchKind, n.Process.TmuxSession, n.Paused = tree.BranchAgent, "fix-loader", true
	rows := arborRows(ProjectTree{ID: "p", Tree: tm})
	if len(rows) != 1 || rows[0].Name != "fix-loader" {
		t.Errorf("paused branch rows = %+v, want one named fix-loader", rows)
	}
}
