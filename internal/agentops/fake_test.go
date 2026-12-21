package agentops

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/llm"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// fakeHost is the shell as the agentops engine sees it: a tree, a cursor, some
// settings and a list of Claude Code sessions, all in memory. It records what
// the State asked of it so a test can check it.
type fakeHost struct {
	t    *testing.T
	tree *tree.Manager

	startNotes map[string]string // StartNote's answers, by session

	cursor string // the node under the tree cursor
	notice string
	events []string // lines written to the daily log
	saves  int      // how many times the session was saved

	ws        *workspace.Workspace // nil means no project
	focused   bool                 // the right pane was given the keyboard
	titleOpen bool

	// Settings. provider "" means no key setup.
	provider   string
	model      string
	small      string // the summary model setting
	builtModel string // the model the last provider was built for
	effort     string
	notReady   map[string]string // backend id -> why it can't run

	usageText   string
	usageWindow llm.UsageWindow

	// The Agents view's side.
	polled   bool
	sessions []claudecode.Session
	misses   map[string]int
	born     map[string]time.Time

	// The project's agents as nodes (agents_test.go).
	entries       []AgentEntry // what the Agents view says the project has
	reviewDir     string       // the open review's folder; "" means none
	reviewBranch  string
	reviewRunning bool

	resumeErrByName     map[string]error // ResumeAgent fails for these names
	resumeSessionByName map[string]string
	outsideStopErrs     map[int]error         // OutsideStop fails for these pids
	launches            map[int]RestartLaunch // LaunchOf answers by pid
	bgCommands          map[int][]string      // BackgroundCommands answers by pid
	bgWhy               map[int]string        // BackgroundCommands can't tell for these pids
	launchWhy           map[int]string        // pids whose argument list can\'t be read
	keeps               []keepCall            // ResumeKeeping calls
	ownSession          string                // the tmux session Arbor runs in
	restartRows         []RestartRow          // what :restart is offered (restartall_test.go)

	// What a fold opens with (sidechat_test.go).
	sources    map[string]SideSource // what SideSource answers, by row key
	sourceAsks []string              // the keys it was asked about
	sends      []sentToAgent         // what was typed into agents
	sendRefuse string                // when set, SendToAgent refuses with this notice
	edits      []string              // the texts handed to the editor
	identities map[string][2]string  // AgentIdentity by key: pane, thread
	sendErr    error                 // when set, a send that was accepted then fails

	// Agent folds (agentfold_test.go).
	projectPath string            // the project folder; "" means /tmp/proj
	bound       string            // the project InProject points the engine at now; "" means p1
	inProjects  []string          // every InProject call, in order
	inErr       map[string]string // project id -> why InProject can't run there
	rowsAsked   []string          // the project the engine worked on at each RestartRows call
	shownPane   string            // the pane shown beside Arbor, "" for none
	hideErr     error             // when set, putting the shown pane back fails
	calls       []string          // "hide" and "stop" in the order they happened
	stopCalls   []string          // "session pane pid" of each StopStartedAgent
	stopErr     error             // when set, StopStartedAgent refuses with it
	stopText    string            // when set, what StopStartedAgent says it did
	panesIn     []string          // what PanesInFolder answers
	paneAsks    []string          // what PanesInFolder was asked

	// Pause and resume (ship_test.go).
	resumes     []resumeCall // each ResumeAgent call
	resumeErr   error        // when set, ResumeAgent fails with it
	resumeFresh bool         // ResumePaused answers that it started fresh

	deleted []string // what AgentDeleted was told, "node key session"

	// Agents Arbor did not start (outside_test.go).
	outsideRefusal     string            // what OutsideForkRefusal answers
	outsideStopRefusal string            // what OutsideStopRefusal answers
	outsideStops       []outsideStopCall // each OutsideStop call
	outsideStopErr     error             // when set, OutsideStop fails with it

	// Restores after a restart (restore_test.go).
	running       map[int]string           // ProcessGone: the recorded pids still running, with their start
	asked         map[int]bool             // ProcessGone: the pids the last poll read; nil means every pid
	restores      []RestoreSpec            // each RestoreAgent call
	restoreErr    error                    // when set, RestoreAgent fails with it
	restoreRes    *RestoreResult           // when set, what RestoreAgent answers (else the old name, %88, 8888)
	restoreResBy  map[string]RestoreResult // what RestoreAgent answers for these tmux names
	restoreErrBy  map[string]error         // RestoreAgent fails for these tmux names
	noted         []RestoreResult          // each NoteRestarted call
	notedSpecs    []RestoreSpec            // and its spec
	restoreWhy    string                   // what RestoreRefusal answers
	server        string                   // TmuxServer: the server the last poll saw ("" none)
	serverUnknown bool                     // TmuxServer: tmux could not be asked
	psNow         map[int]string
	psNowAsked    map[int]bool
	panesNow      []TmuxPane
	panesErr      error
	nowReads      int

	// Records a restart left stale (restore.go, repairStale).
	live     map[string]LiveProcess // what RestartedProcessOf answers, by node id
	liveAsks []string               // the nodes it was asked about

	// rowsIn is what RestartRows answers while a project is open, by project
	// id; a project with none answers restartRows.
	rowsIn map[string][]RestartRow

	// What the engine remembers by node id (state.go), the engine itself, and
	// the other projects' engines R restores in (nil: only this one).
	book    Book
	self    *State
	engines []*State
	held    map[string]string // HeldWhy: projects another window holds, with why
	// claimedElsewhere are the conversations another window is restoring
	// (ClaimRestore refuses them).
	claimedElsewhere map[string]bool
	// conversationRuns answers ConversationCheck: why a conversation can't be
	// resumed now, by id.
	conversationRuns map[string]string
	claimsOut        int            // claims taken and not given back yet
	claimsHeld       map[string]int // the claims this host holds now, by key
	// home, when set, is the Arbor home the start claims are taken in, as a
	// real window takes them (two hosts on one home are two windows).
	home *workspace.Workspace
	// duringStart, when set, runs inside every start in tmux (ResumeAgent,
	// ResumePaused, ResumeKeeping, RestoreAgent), as the start runs: what a
	// poll in that moment sees.
	duringStart func()
	endsAtOnce  bool // a started process is gone at the second look (Identifier)
}

func (h *fakeHost) Book() *Book { return &h.book }

// ProjectEngines is this engine, then the other projects' a test set.
func (h *fakeHost) ProjectEngines() []*State { return append([]*State{h.self}, h.engines...) }

// InProject runs fn at once with the engine pointed at project id (the fake
// has no locks), unless inErr says why it can't.
func (h *fakeHost) InProject(id string, fn func()) string {
	h.inProjects = append(h.inProjects, id)
	if why := h.inErr[id]; why != "" {
		return why
	}
	prev := h.bound
	h.bound = id
	defer func() { h.bound = prev }()
	fn()
	return ""
}

// HeldWhy: why another window holds a project (held), "" for none.
func (h *fakeHost) HeldWhy(id string) string { return h.held[id] }

func (h *fakeHost) ProcessGone(pid int, start string) (bool, bool) {
	if h.asked != nil && !h.asked[pid] {
		return false, false
	}
	got, ok := h.running[pid]
	switch {
	case !ok:
		return true, true
	case start == "":
		return false, true
	}
	return got != start, true
}

func (h *fakeHost) RestoreRefusal() string { return h.restoreWhy }

func (h *fakeHost) ProcessReader() func([]int) (map[int]string, map[int]bool) {
	running, only := maps.Clone(h.psNow), maps.Clone(h.psNowAsked)
	return func(pids []int) (map[int]string, map[int]bool) {
		h.nowReads++
		starts, asked := map[int]string{}, map[int]bool{}
		for _, pid := range pids {
			if only != nil && !only[pid] {
				continue
			}
			asked[pid] = true
			if s, ok := running[pid]; ok {
				starts[pid] = s
			}
		}
		return starts, asked
	}
}

func (h *fakeHost) PaneReader() func(context.Context) ([]TmuxPane, error) {
	panes, err := slices.Clone(h.panesNow), h.panesErr
	return func(context.Context) ([]TmuxPane, error) {
		h.nowReads++
		return panes, err
	}
}

// RestartedProcessOf answers from live, by node id (repairStale).
func (h *fakeHost) RestartedProcessOf(n *tree.Node) (LiveProcess, bool) {
	h.liveAsks = append(h.liveAsks, n.ID)
	p, ok := h.live[n.ID]
	return p, ok
}

// TmuxServer answers the server the last poll saw; serverUnknown makes tmux
// unanswerable.
func (h *fakeHost) TmuxServer() (string, bool) { return h.server, !h.serverUnknown }

// TrackedNode is the tracking rule over the fake's records and listed
// entries, with ps answering from running (and asked).
func (h *fakeHost) TrackedNode(id string) *tree.Node {
	_, node, ok := h.TrackIndex().Record(tracking.Local, id)
	if n := h.tree.Get(node); ok && n != nil && n.Status != tree.StatusKilled {
		return n
	}
	return nil
}

// TrackIndex is the tracking rule over the fake's records (of its project)
// and listed entries, with ps answering from running (and asked).
func (h *fakeHost) TrackIndex() *tracking.Index {
	var facts []tracking.RecordFacts
	for _, n := range h.tree.State().Nodes {
		if tracking.BindsByProcess(n) { // the production rule's membership
			facts = append(facts, tracking.FactsOf(h.Project().ID, n, false))
		}
	}
	var sightings []tracking.Sighting
	// A restart row a test sets is the listing of its id this poll (it is
	// read for :restart, after the entries the rig started with).
	rows := append([]RestartRow(nil), h.restartRows...)
	for _, rs := range h.rowsIn {
		rows = append(rows, rs...)
	}
	rowIDs := map[string]bool{}
	for _, r := range rows {
		rowIDs[r.ListID] = true
	}
	for _, e := range h.entries {
		if e.Worker || e.ID == "" || rowIDs[e.ID] {
			continue
		}
		first := tracking.Proc{PID: e.PanePID}
		if first.PID <= 1 || first.PID == e.PID {
			first = tracking.Proc{PID: e.PID, Start: e.ProcStart}
		}
		sg := tracking.Sighting{ListID: e.ID, Conv: e.SessionID, Proc: tracking.Proc{PID: e.PID, Start: e.ProcStart}, Interactive: true, Cwd: e.Cwd}
		if e.Pane != "" {
			sg.Pane = tracking.Pane{Server: h.server, Session: e.TmuxName, ID: e.Pane, First: first}
		}
		sightings = append(sightings, sg)
	}
	// The restart rows and the sessions are listings of the same poll (the
	// real Index sees every listing, filed in any project or none).
	seen := map[string]bool{}
	for _, s := range sightings {
		seen[s.ListID] = true
	}
	for _, s := range h.sessions {
		if s.ID == "" || seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		sightings = append(sightings, tracking.Sighting{ListID: s.ID, Conv: s.SessionID, Proc: tracking.Proc{PID: s.PID}, Interactive: true, Cwd: s.Cwd})
	}
	for _, r := range rows {
		if r.ListID == "" || r.NodeRow || r.Worker || seen[r.ListID] {
			continue
		}
		seen[r.ListID] = true
		sg := tracking.Sighting{ListID: r.ListID, Conv: r.SessionID, Proc: tracking.Proc{PID: r.PID, Start: r.ProcStart}, Interactive: true, Cwd: r.Cwd}
		if r.Pane != "" {
			sg.Pane = tracking.Pane{Server: h.server, Session: r.TmuxName, ID: r.Pane, First: tracking.Proc{PID: r.PID, Start: r.ProcStart}}
		}
		sightings = append(sightings, sg)
	}
	// ps: a made-up running process answers its start; a process the poll
	// lists runs (with the start its card gave, else a fixed one), as the
	// real poll's ps read finds it.
	listed := map[int]string{}
	for _, s := range sightings {
		if s.Proc.PID > 1 && listed[s.Proc.PID] == "" {
			listed[s.Proc.PID] = s.Proc.Start
			if s.Proc.Start == "" {
				listed[s.Proc.PID] = "S" + strconv.Itoa(s.Proc.PID)
			}
		}
	}
	ps := func(pid int) (string, bool) {
		if h.asked != nil && !h.asked[pid] {
			return "", false
		}
		if start, ok := h.running[pid]; ok {
			return start, true
		}
		return listed[pid], true
	}
	return tracking.Build(facts, sightings, ps)
}

// Identifier answers from the made-up processes that run.
func (h *fakeHost) Identifier() func(context.Context, int) (string, string) {
	running, server, ends := h.running, h.server, h.endsAtOnce
	looks := map[int]int{}
	return func(_ context.Context, pid int) (string, string) {
		looks[pid]++
		if ends && looks[pid] > 1 {
			return "", server
		}
		return running[pid], server
	}
}

func (h *fakeHost) RestoreAgent(_ context.Context, spec RestoreSpec) (RestoreResult, error) {
	h.restores = append(h.restores, spec)
	if h.duringStart != nil {
		h.duringStart()
	}
	if err := h.restoreErrBy[spec.Name]; err != nil {
		return RestoreResult{}, err
	}
	if res, ok := h.restoreResBy[spec.Name]; ok {
		return res, nil
	}
	if h.restoreErr != nil {
		return RestoreResult{}, h.restoreErr
	}
	if h.restoreRes != nil {
		return *h.restoreRes, nil
	}
	return RestoreResult{Pane: tracking.Pane{Session: spec.Name, ID: "%88", First: tracking.Proc{PID: 8888}}, Reused: true}, nil
}

func (h *fakeHost) NoteRestarted(spec RestoreSpec, res RestoreResult) {
	h.noted = append(h.noted, res)
	h.notedSpecs = append(h.notedSpecs, spec)
}

// resumeCall is one ResumeAgent call.
type resumeCall struct {
	Runtime, ID, Dir, Name string
	Skip                   bool
}

func (h *fakeHost) StartNote(session string) string { return h.startNotes[session] }

func (h *fakeHost) ResumeAgent(_ context.Context, runtime, id, dir, name string, skip bool) (string, string, int, error) {
	h.resumes = append(h.resumes, resumeCall{runtime, id, dir, name, skip})
	if h.duringStart != nil {
		h.duringStart()
	}
	if err := h.resumeErrByName[name]; err != nil {
		return "", "", 0, err
	}
	if h.resumeErr != nil {
		return "", "", 0, h.resumeErr
	}
	if s := h.resumeSessionByName[name]; s != "" {
		return s, "%77", 7777, nil
	}
	return name, "%77", 7777, nil
}

func (h *fakeHost) ResumePaused(ctx context.Context, runtime, id, dir, name string, skip bool) (string, string, int, bool, error) {
	s, p, pid, err := h.ResumeAgent(ctx, runtime, id, dir, name, skip)
	return s, p, pid, err == nil && h.resumeFresh, err
}

func (h *fakeHost) PanesInFolder(_ context.Context, dir, except string) ([]string, error) {
	h.paneAsks = append(h.paneAsks, dir+" except "+except)
	return h.panesIn, nil
}

func (h *fakeHost) PutBackShown(_ context.Context, pane string) error {
	if h.shownPane != "" && h.shownPane == pane {
		h.calls = append(h.calls, "hide")
		if h.hideErr != nil {
			return h.hideErr
		}
	}
	return nil
}

func (h *fakeHost) StopStartedAgent(_ context.Context, session, pane string, pid int) (string, error) {
	h.calls = append(h.calls, "stop")
	h.stopCalls = append(h.stopCalls, fmt.Sprintf("%s %s %d", session, pane, pid))
	if h.stopErr != nil {
		return "", h.stopErr
	}
	if h.stopText != "" {
		return h.stopText, nil
	}
	return "was stopped", nil
}

// sentToAgent is one SendToAgent call.
type sentToAgent struct{ Key, Prefix, Text string }

func (h *fakeHost) SideSource(key string, maxTail int) SideSource {
	h.sourceAsks = append(h.sourceAsks, key)
	if maxTail != maxSideTail {
		h.t.Errorf("the State asked for a tail of %d characters, want %d", maxTail, maxSideTail)
	}
	return h.sources[key]
}

func (h *fakeHost) SendToAgent(key, prefix, text string) (tea.Cmd, bool) {
	if h.sendRefuse != "" {
		h.notice = h.sendRefuse
		return nil, false
	}
	h.sends = append(h.sends, sentToAgent{key, prefix, text})
	err := h.sendErr
	return func() tea.Msg { return fakeSendDone{err} }, true
}

// fakeSendDone is the fake's result of a send, like the Agents view's ReplyDoneMsg.
type fakeSendDone struct{ Err error }

func (h *fakeHost) SendResult(msg tea.Msg) (bool, error) {
	if d, ok := msg.(fakeSendDone); ok {
		return true, d.Err
	}
	return false, nil
}

func (h *fakeHost) EditText(text string, done func(string, error) tea.Msg) tea.Cmd {
	h.edits = append(h.edits, text)
	return func() tea.Msg { return done(text+" (edited)", nil) }
}

// newFakeHost builds a host with a fresh tree (one root node) and a provider
// selected, the way a real session would be set up.
func newFakeHost(t *testing.T) *fakeHost {
	t.Helper()
	m := tree.NewManager("Root")
	return &fakeHost{
		t: t, tree: m, cursor: m.State().ActiveNodeID, ws: workspace.Open(t.TempDir()),
		provider: keys.ClaudeCode, model: "fake-model",
		notReady: map[string]string{}, misses: map[string]int{}, born: map[string]time.Time{},
		server: "srv-1", // tmux answers, as it does wherever Arbor runs agents
	}
}

// newState builds a State on the host whose factory gives out the fake
// provider, so nothing ever reaches the network.
func newState(t *testing.T, fake llm.Provider) (*State, *fakeHost) {
	t.Helper()
	h := newFakeHost(t)
	st := &State{}
	h.self = st
	st.Start(h)
	st.Factory = func(_, model, _ string) (llm.Provider, error) { h.builtModel = model; return fake, nil }
	return st, h
}

// newFakeProvider is the testkit's scripted provider with the given reply.
func newFakeProvider(chunks ...string) *testkit.FakeProvider {
	return &testkit.FakeProvider{Chunks: chunks}
}

func (h *fakeHost) SetNotice(text string)           { h.notice = text }
func (h *fakeHost) Workspace() *workspace.Workspace { return h.ws }
func (h *fakeHost) Project() workspace.Project {
	path := "/tmp/proj"
	if h.projectPath != "" {
		path = h.projectPath
	}
	id := "p1"
	if h.bound != "" {
		id = h.bound
	}
	return workspace.Project{ID: id, Name: "Proj", Path: path}
}
func (h *fakeHost) Tree() *tree.Manager { return h.tree }

func (h *fakeHost) LogEvent(text string) error {
	h.events = append(h.events, text)
	return nil
}

func (h *fakeHost) LogSeen(text string) { h.events = append(h.events, text) }

func (h *fakeHost) ConversationCheck() func(id, dir string) string {
	runs := h.conversationRuns
	return func(id, _ string) string { return runs[id] }
}

func (h *fakeHost) ClaimRestore(conv string) (func(), error) {
	if h.claimedElsewhere[conv] {
		return nil, ErrRestoringElsewhere
	}
	var lock *workspace.Lock
	if h.home != nil {
		var err error
		if lock, err = h.home.LockRestore(conv); errors.Is(err, workspace.ErrLocked) {
			return nil, ErrRestoringElsewhere
		} else if err != nil {
			return nil, err
		}
	}
	if h.claimsHeld == nil {
		h.claimsHeld = map[string]int{}
	}
	h.claimsOut++
	h.claimsHeld[conv]++
	given := false
	return func() {
		if !given {
			given = true
			h.claimsOut--
			if h.claimsHeld[conv]--; h.claimsHeld[conv] == 0 {
				delete(h.claimsHeld, conv)
			}
			lock.Release()
		}
	}, nil
}

// StartClaimed is the shared look. With no home it answers only for other
// windows (claimedElsewhere): this window's own claims are found in its
// Book, and a test can tell that check is there. With a home it is the
// real look, which sees this window's claims too.
func (h *fakeHost) StartClaimed(key string) bool {
	if h.home != nil {
		return h.home.RestoreClaimed(key)
	}
	return h.claimedElsewhere[key]
}

func (h *fakeHost) CursorNode() *tree.Node       { return h.tree.Get(h.cursor) }
func (h *fakeHost) SetCursor(id string)          { h.cursor = id }
func (h *fakeHost) FocusChat() tea.Cmd           { h.focused = true; return nil }
func (h *fakeHost) Persist()                     { h.saves++ }
func (h *fakeHost) RefreshChat()                 {}
func (h *fakeHost) SetTitlePrompt(open bool)     { h.titleOpen = open }
func (h *fakeHost) ModelLabel(*tree.Node) string { return h.model }
func (h *fakeHost) UsageText() string            { return h.usageText }

func (h *fakeHost) SetUsage(w llm.UsageWindow) {
	h.usageWindow = w
	h.usageText = fmt.Sprintf("%s: %d%% used", w.Label, int(w.Used*100+0.5)) // the shell words it
}

func (h *fakeHost) SelectedProvider() string         { return h.provider }
func (h *fakeHost) EffectiveModel() string           { return h.model }
func (h *fakeHost) SummaryModel() string             { return h.small }
func (h *fakeHost) ProviderModel(string) string      { return h.model }
func (h *fakeHost) ProviderEffort(string) string     { return h.effort }
func (h *fakeHost) BackendNotReady(id string) string { return h.notReady[id] }

func (h *fakeHost) AgentsPolled() bool                  { return h.polled }
func (h *fakeHost) AgentSessions() []claudecode.Session { return h.sessions }
func (h *fakeHost) SessionByID(id string) *claudecode.Session {
	for i := range h.sessions {
		if h.sessions[i].ID == id {
			return &h.sessions[i]
		}
	}
	return nil
}
func (h *fakeHost) ForgetMiss(id string)  { delete(h.misses, id) }
func (h *fakeHost) AddMiss(id string) int { h.misses[id]++; return h.misses[id] }
func (h *fakeHost) MissesToRemove() int   { return 3 }

// The fake holds one project: nothing is recorded or listed elsewhere.
func (h *fakeHost) WaitsToBeRecorded(string) bool { return false }

// NameFree is the name table over the fake's one tree.
func (h *fakeHost) NameFree(name, project, node string) bool {
	book := tracking.NameBook{}
	for _, n := range h.tree.State().Nodes {
		book.Add(h.Project().ID, n)
	}
	return book.Free(name, tracking.NameHolder{Project: project, Node: node})
}

// The project's agents as nodes. The fake serves a list a test sets, and
// records what the State asked of the Agents view instead of doing it.
func (h *fakeHost) ProjectAgents() []AgentEntry { return h.entries }
func (h *fakeHost) ReviewTarget() (string, string, bool, bool) {
	return h.reviewDir, h.reviewBranch, h.reviewRunning, h.reviewDir != ""
}

// updateIn hands a message to the State with the engine pointed at the
// project the message belongs to (MsgProject), as the shell does.
func updateIn(st *State, msg tea.Msg) (tea.Cmd, bool) {
	h, ok := st.host.(*fakeHost)
	if p := MsgProject(msg); ok && p != "" {
		prev := h.bound
		h.bound = p
		defer func() { h.bound = prev }()
	}
	return st.Update(msg)
}

// drain runs a command and everything it leads to: each message goes back
// into the State's Update, like Bubbletea's loop does, until nothing is left
// to wait for.
func drain(t *testing.T, st *State, cmd tea.Cmd) {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for steps := 0; len(queue) > 0; steps++ {
		if steps > 500 {
			t.Fatal("the commands never ended")
		}
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		// tea.Sequence's message is an unexported list of commands: run them
		// in order, like Bubbletea does.
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice && v.Type().Elem() == reflect.TypeOf(tea.Cmd(nil)) {
			for i := 0; i < v.Len(); i++ {
				queue = append(queue, v.Index(i).Interface().(tea.Cmd))
			}
			continue
		}
		// The Agents view takes a send's result and sets its own line, as
		// handleAnswerMsg does: whatever a fold says must come after it.
		if d, ok := msg.(fakeSendDone); ok {
			if h, ok := st.host.(*fakeHost); ok {
				h.notice = "Replied to the parent"
				if d.Err != nil {
					h.notice = "Could not send the reply: " + d.Err.Error()
				}
			}
		}
		if next, handled := updateIn(st, msg); handled {
			queue = append(queue, next)
		}
	}
}

func (h *fakeHost) AgentIdentity(key string, withThread bool) (string, string, bool) {
	id, ok := h.identities[key]
	if !withThread {
		id[1] = ""
	}
	return id[0], id[1], ok
}

// Agents Arbor did not start (outside_test.go).
type outsideStopCall struct {
	PID   int
	Start string
}

// AgentDeleted records "nodeID key sessionID" of each agent d took off the list
// (deleteagent_test.go).
func (h *fakeHost) AgentDeleted(_, nodeID, key, sessionID string) {
	h.deleted = append(h.deleted, nodeID+" "+key+" "+sessionID)
}

func (h *fakeHost) OutsideForkRefusal(*tree.Node) string { return h.outsideRefusal }
func (h *fakeHost) OutsideStopRefusal(*tree.Node) string { return h.outsideStopRefusal }
func (h *fakeHost) OutsideStop(_ context.Context, pid int, start string) error {
	h.outsideStops = append(h.outsideStops, outsideStopCall{pid, start})
	if err := h.outsideStopErrs[pid]; err != nil {
		return err
	}
	return h.outsideStopErr
}

func (h *fakeHost) BackgroundCommands(pid int) ([]string, string) {
	return h.bgCommands[pid], h.bgWhy[pid]
}

func (h *fakeHost) LaunchOf(pid int, _ string) (RestartLaunch, string) {
	if why := h.launchWhy[pid]; why != "" {
		return RestartLaunch{}, why
	}
	return h.launches[pid], ""
}

func (h *fakeHost) ResumeKeeping(_ context.Context, id, dir, name string, l RestartLaunch) (string, string, int, error) {
	h.keeps = append(h.keeps, keepCall{id, dir, name, l.Model})
	if h.duringStart != nil {
		h.duringStart()
	}
	if err := h.resumeErrByName[name]; err != nil {
		return "", "", 0, err
	}
	return name, "%78", 7878, nil
}

func (h *fakeHost) OwnTmuxSession() string { return h.ownSession }
func (h *fakeHost) RestartRows() []RestartRow {
	h.rowsAsked = append(h.rowsAsked, h.Project().ID)
	if rows, ok := h.rowsIn[h.Project().ID]; ok {
		return rows
	}
	return h.restartRows
}

// keepCall is one ResumeKeeping call.
type keepCall struct{ ID, Dir, Name, Model string }
