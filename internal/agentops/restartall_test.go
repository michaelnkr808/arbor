package agentops

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// These tests cover :restart (restartall.go): who is offered, the confirm
// pane, one agent at a time, and one failure never stopping the rest.

// The tests have no Claude Code transcripts on disk: every conversation counts
// as saved, except in the test that says otherwise.
func init() { conversationSaved = func(string, string) bool { return true } }

// An agent whose conversation has no transcript can't be resumed, so :restart
// leaves it running instead of stopping it for good. (That once left
// api-lab-presentations and api-lab-experiment stopped and paused, with ids
// that have no transcript anywhere.)
func TestRestartLeavesAloneAnAgentWhoseConversationIsNotSaved(t *testing.T) {
	was := conversationSaved
	conversationSaved = func(id, _ string) bool { return id != "sid-fresh" }
	defer func() { conversationSaved = was }()
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("fresh", 101), restartRow("talked", 102)}
	r.beginRestart(t)
	if items := r.st.fold.Restart.Items; len(items) != 1 || items[0].Row.Name != "talked" {
		t.Fatalf("items = %+v", items)
	}
	if s := r.st.fold.Restart.Skipped; len(s) != 1 || s[0].Name != "fresh" || !strings.Contains(s[0].Why, "no saved transcript") {
		t.Errorf("skipped = %+v", s)
	}
	r.press(t, "y")
	if len(r.h.outsideStops) != 1 || r.h.outsideStops[0].PID != 102 {
		t.Errorf("stops = %v (the fresh agent must not be stopped)", r.h.outsideStops)
	}
}

// The real check: a transcript in the folder's own Claude Code session folder.
func TestConversationSavedLooksForTheTranscript(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	if was := conversationSaved; was != nil {
		defer func() { conversationSaved = was }()
	}
	conversationSaved = realConversationSaved
	if conversationSaved("sess-1", dir) {
		t.Fatal("saved with no transcript")
	}
	sdir := filepath.Join(home, ".claude", "projects", crew.Slug(realOrClean(dir)))
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdir, "sess-1.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !conversationSaved("sess-1", dir) || conversationSaved("sess-2", dir) || conversationSaved("../x", dir) {
		t.Error("the transcript check is wrong")
	}
}

// After :restart the node still stands for the agent: it is written to the
// session file before the list shows the agent again (an agent node with no
// id is not saved, and :restart opens the next project at once), it is no
// longer "stopped by a restart", and the Agents view is told Arbor started it.
// (A :restart over several projects once lost the nodes of
// web-app-presentations, api-lab-presentations and api-lab-experiment this
// way; they came back only as nodes Arbor did not start, which a restart then
// dropped without a trace.)
func TestARestartedAgentStaysArborsOwnAndIsSaved(t *testing.T) {
	r := newFoldRig(t, true)
	own := r.h.tree.Get(r.child.ID)
	own.StoppedByRestart = false
	adopted, err := r.h.tree.AddAgentNode(tree.RootID, "alpha", tree.NodeAgent, "claude:alpha")
	if err != nil {
		t.Fatal(err)
	}
	adopted.ClaudeID, adopted.AgentRuntime, adopted.Outside = "alpha", tree.RuntimeClaude, true
	adopted.Process.ClaudePID, adopted.Process.ClaudeStart = 101, "start-alpha"
	r.h.restartRows = []RestartRow{restartRow("alpha", 101), ownRestartRow(r)}
	r.h.launches = map[int]RestartLaunch{101: {Model: "fable", Skip: true}}
	r.beginRestart(t)
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "Restarted 2 agents") {
		t.Fatalf("notice %q", r.h.notice)
	}
	if len(r.h.noted) != 2 {
		t.Errorf("the Agents view was told of %d restarts, want 2", len(r.h.noted))
	}
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, r.h.tree.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{own.ID, adopted.ID} {
		got := loaded.Nodes[id]
		switch {
		case got == nil:
			t.Errorf("node %s was not saved", id)
		case got.Outside || got.StoppedByRestart || got.Paused || got.Process.TmuxSession == "" || got.Process.TmuxPID == 0 || got.ResumeID == "":
			t.Errorf("node %s saved as %+v", id, got)
		}
	}
	if a := loaded.Nodes[adopted.ID]; a != nil && !a.Kept {
		t.Errorf("the adopted agent is not kept: %+v", a)
	}
	// Taken over: asked as the tmux session it ran in (asked_name), so a
	// clash suffix a later start gets is dropped again.
	if a := loaded.Nodes[adopted.ID]; a == nil || a.AskedName != "t-alpha" {
		t.Errorf("the adopted agent's asked name: %+v", a)
	}
	if o := loaded.Nodes[own.ID]; o == nil || o.AskedName != "" {
		t.Errorf("the agent Arbor started got an asked name it never had: %+v", o)
	}
}

func restartRow(name string, pid int) RestartRow {
	return RestartRow{
		Key: "claude:" + name, Name: name, ProjectID: "px", Project: "Proj X", Runtime: tree.RuntimeClaude, State: "idle",
		ListID: name, SessionID: "sid-" + name, Cwd: "/work/" + name, TmuxName: "t-" + name, Pane: "%9",
		PID: pid, ProcStart: "start-" + name, Outside: true,
	}
}

// ownRestartRow is the rig's child, the agent Arbor started.
func ownRestartRow(r *foldRig) RestartRow {
	r.child.ResumeID = "sess-C1" // the conversation its listing shows
	return RestartRow{Key: "claude:C1", Name: "own", Project: "Proj", Runtime: tree.RuntimeClaude, State: "idle", ListID: "C1",
		SessionID: "sess-C1", Cwd: r.cwt, TmuxName: "add-b", Pane: "%5", PID: 4242, ProcStart: "S4242"}
}

func (r *foldRig) beginRestart(t *testing.T) {
	t.Helper()
	r.h.polled = true
	drain(t, r.st, r.st.beginRestartAll(false))
	if !r.st.AgentFoldOpen() || r.st.fold.Mode != modeRestartAll {
		t.Fatalf("no :restart pane; notice %q", r.h.notice)
	}
}

func TestRestartKeepsIdleAgentsAndSkipsTheRest(t *testing.T) {
	r := newFoldRig(t, true)
	working := restartRow("busy", 102)
	working.State = "working"
	asking := restartRow("asks", 103)
	asking.State = "needs-you"
	startup := restartRow("startup", 104)
	startup.Startup = true
	worker := restartRow("wk", 105)
	worker.Worker = true
	codex := restartRow("cdx", 106)
	codex.Runtime = tree.RuntimeCodex
	paused := RestartRow{Name: "sleeper", Project: "Proj", State: "paused", NodeRow: true}
	host := restartRow("home", 107)
	host.OwnHost = true
	r.h.restartRows = []RestartRow{restartRow("idle-out", 101), ownRestartRow(r), working, asking, startup, worker, codex, paused, host}
	r.beginRestart(t)

	var items []string
	for _, it := range r.st.fold.Restart.Items {
		items = append(items, it.Row.Name)
	}
	// The open project's agents come first, then each other project's (one
	// switch per project), so "own" now precedes "idle-out", which is in px.
	if want := []string{"own", "idle-out"}; !reflect.DeepEqual(items, want) {
		t.Fatalf("restarts %v, want %v", items, want)
	}
	skipped := map[string]string{}
	for _, s := range r.st.fold.Restart.Skipped {
		skipped[s.Name] = s.Why
	}
	if r.st.fold.Restart.Workers != 1 || !strings.Contains(r.st.AgentFoldView(), "1 crew worker: they belong to their leads") {
		t.Errorf("the worker was not left alone with one line: %d", r.st.fold.Restart.Workers)
	}
	for name, want := range map[string]string{
		"busy": "working", "asks": "waiting for you", "startup": "startup question", "cdx": "Codex", "sleeper": "paused", "home": "tmux session Arbor is in",
	} {
		if !strings.Contains(skipped[name], want) {
			t.Errorf("%s skipped with %q, want %q in it", name, skipped[name], want)
		}
	}
}

func TestRestartLeavesALeadWithRunningWorkersAlone(t *testing.T) {
	r := newFoldRig(t, true)
	lead := restartRow("lead", 101)
	lead.LiveWorkers = 2
	ownLead := ownRestartRow(r)
	ownLead.LiveWorkers = 1
	r.h.restartRows = []RestartRow{lead, ownLead, restartRow("plain", 102)}
	r.beginRestart(t)
	run := r.st.fold.Restart
	if len(run.Items) != 1 || run.Items[0].Row.Name != "plain" {
		t.Errorf("items = %+v", run.Items)
	}
	want := map[string]string{"lead": "2 workers still running", "own": "1 worker still running"}
	for _, s := range run.Skipped {
		if want[s.Name] != s.Why {
			t.Errorf("skipped %q: %q", s.Name, s.Why)
		}
		delete(want, s.Name)
	}
	if len(want) != 0 {
		t.Errorf("not skipped: %v", want)
	}
}

func TestRestartSkipsAnAgentWithBackgroundCommands(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.bgCommands = map[int][]string{101: {"sleep"}, 102: {"npm", "sleep"}, 103: {"a", "b", "c", "d"}}
	r.h.bgWhy = map[int]string{104: "can't check"}
	rows := []RestartRow{restartRow("one", 101), restartRow("two", 102), restartRow("four", 103), restartRow("blind", 104), restartRow("clear", 105)}
	r.h.restartRows = rows
	r.beginRestart(t)
	run := r.st.fold.Restart
	if len(run.Items) != 1 || run.Items[0].Row.Name != "clear" {
		t.Errorf("items = %+v", run.Items)
	}
	want := map[string]string{
		"one":   "a background command is still running (sleep)",
		"two":   "2 background commands are still running (npm, sleep)",
		"four":  "4 background commands are still running (a, b, c, ...)",
		"blind": "Arbor can't check its background commands",
	}
	for _, s := range run.Skipped {
		if want[s.Name] != s.Why {
			t.Errorf("skipped %q: %q", s.Name, s.Why)
		}
		delete(want, s.Name)
	}
	if len(want) != 0 {
		t.Errorf("not skipped: %v", want)
	}
}

func TestRestartCantCheckBackgroundCommandsWithoutAPid(t *testing.T) {
	r := newFoldRig(t, true)
	if why := r.st.restartBackgroundWhy(RestartRow{}); why != "Arbor can't check its background commands" {
		t.Errorf("why = %q", why)
	}
}

func TestRestartFailsAnAgentThatGotABackgroundCommandAfterTheQuestion(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("lead", 101), restartRow("next", 102)}
	r.beginRestart(t)
	r.h.bgCommands = map[int][]string{101: {"npm"}}
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "lead (a background command is still running (npm))") {
		t.Errorf("notice = %q", r.h.notice)
	}
	if len(r.h.outsideStops) != 1 || r.h.outsideStops[0].PID != 102 {
		t.Errorf("stops = %+v, want only pid 102", r.h.outsideStops)
	}
}

func TestRestartRestartsARowWithNoLiveWorkers(t *testing.T) {
	r := newFoldRig(t, true)
	lead := restartRow("lead", 101) // LiveWorkers 0 and a readable crew
	r.h.restartRows = []RestartRow{lead}
	r.beginRestart(t)
	if items := r.st.fold.Restart.Items; len(items) != 1 || items[0].Row.Name != "lead" {
		t.Errorf("items = %+v", items)
	}
}

func TestRestartSkipsALeadWhoseCrewCannotBeRead(t *testing.T) {
	r := newFoldRig(t, true)
	lead := restartRow("lead", 101)
	lead.CrewUnreadable = true
	r.h.restartRows = []RestartRow{lead, restartRow("plain", 102)}
	r.beginRestart(t)
	run := r.st.fold.Restart
	if len(run.Items) != 1 || run.Items[0].Row.Name != "plain" {
		t.Errorf("items = %+v", run.Items)
	}
	if len(run.Skipped) != 1 || run.Skipped[0].Why != "Arbor can't read its workers" {
		t.Errorf("skipped = %+v", run.Skipped)
	}
}

func TestRestartFailsALeadWhoseCrewBecameUnreadable(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("lead", 101), restartRow("next", 102)}
	r.beginRestart(t)
	bad := restartRow("lead", 101)
	bad.CrewUnreadable = true
	r.h.restartRows = []RestartRow{bad, restartRow("next", 102)}
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "lead (Arbor can't read its workers)") {
		t.Errorf("notice = %q", r.h.notice)
	}
	if len(r.h.outsideStops) != 1 || r.h.outsideStops[0].PID != 102 {
		t.Errorf("stops = %+v, want only pid 102", r.h.outsideStops)
	}
}

func TestRestartFailsALeadThatGotWorkersAfterTheQuestion(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("lead", 101), restartRow("next", 102)}
	r.beginRestart(t)
	busy := restartRow("lead", 101)
	busy.LiveWorkers = 1
	r.h.restartRows = []RestartRow{busy, restartRow("next", 102)}
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "lead (1 worker still running)") {
		t.Errorf("notice = %q", r.h.notice)
	}
	// The lead was never stopped; the run went on and restarted the next one.
	if len(r.h.outsideStops) != 1 || r.h.outsideStops[0].PID != 102 {
		t.Errorf("stops = %+v, want only pid 102", r.h.outsideStops)
	}
	if !strings.Contains(r.h.notice, "Restarted 1 of 2") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestRestartSkipsAnAgentItCannotConfirm(t *testing.T) {
	r := newFoldRig(t, true)
	wrongPane := ownRestartRow(r)
	wrongPane.Pane = "%77"
	r.h.outsideRefusal = "That session has ended or been replaced: its process is not the one Arbor adopted"
	r.h.restartRows = []RestartRow{wrongPane, restartRow("moved", 108)}
	r.h.polled = true
	if cmd := r.st.BeginRestartAll(); cmd != nil || r.st.AgentFoldOpen() {
		t.Fatal("a pane opened with nothing to restart")
	}
	if !strings.Contains(r.h.notice, "No agent can be restarted") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestRestartPaneListsWhoAndWhoIsSkipped(t *testing.T) {
	r := newFoldRig(t, true)
	busy := restartRow("busy", 102)
	busy.State = "working"
	r.h.restartRows = []RestartRow{restartRow("alpha", 101), busy}
	r.beginRestart(t)
	view := r.st.AgentFoldView()
	for _, want := range []string{"Restart 1 idle agent?", "alpha (Proj X) [not started by Arbor]", "Skipped:", "busy (Proj X): working right now", "y restarts", "n cancels", "claude --resume"} {
		if !strings.Contains(view, want) {
			t.Errorf("pane lacks %q:\n%s", want, view)
		}
	}
	if !strings.Contains(r.h.notice, "Restart 1 idle agent? y/n") {
		t.Errorf("notice = %q", r.h.notice)
	}
}

func TestRestartNAndEscChangeNothing(t *testing.T) {
	for _, k := range []string{"n", "esc"} {
		r := newFoldRig(t, true)
		r.h.restartRows = []RestartRow{restartRow("alpha", 101)}
		r.beginRestart(t)
		r.press(t, k)
		if r.st.AgentFoldOpen() || len(r.h.outsideStops) != 0 || len(r.h.resumes) != 0 {
			t.Errorf("%s: open %v stops %v resumes %v", k, r.st.AgentFoldOpen(), r.h.outsideStops, r.h.resumes)
		}
	}
}

func TestRestartRestartsEachInItsOwnConversation(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("alpha", 101), ownRestartRow(r)}
	r.h.launches = map[int]RestartLaunch{101: {Model: "fable"}}
	r.beginRestart(t)
	r.press(t, "y")
	if len(r.h.outsideStops) != 1 || r.h.outsideStops[0] != (outsideStopCall{101, "start-alpha"}) {
		t.Errorf("outside stops = %v", r.h.outsideStops)
	}
	if want := []string{"add-b %5 4242"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("own stops = %v, want %v", r.h.stopCalls, want)
	}
	if want := []resumeCall{{tree.RuntimeClaude, "sess-C1", r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes = %v, want %v", r.h.resumes, want)
	}
	// the adopted one keeps its flags and its tmux name
	if want := []keepCall{{"sid-alpha", "/work/alpha", "t-alpha", "fable"}}; !reflect.DeepEqual(r.h.keeps, want) {
		t.Errorf("keeps = %v, want %v", r.h.keeps, want)
	}
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Restarted 2 agents") {
		t.Errorf("open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	n := r.h.tree.Get(r.child.ID)
	if n.Paused || n.Process.TmuxSession != "add-b" || n.Process.TmuxPane != "%77" || n.Process.TmuxPID != 7777 {
		t.Errorf("node not following the new process: %+v", n)
	}
}

func TestRestartDoesOneAgentAtATime(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("a", 1001), restartRow("b", 1002), restartRow("c", 1003)}
	r.beginRestart(t)
	cmd := r.st.ConfirmKey(keyOf("y"))
	cmd, _ = updateIn(r.st, cmd()) // the run goes on in the agents' project, px
	if len(r.h.outsideStops) != 0 {
		t.Fatal("y ran something before its command did")
	}
	next, _ := updateIn(r.st, cmd())
	if len(r.h.outsideStops) != 1 || len(r.h.keeps) != 1 {
		t.Fatalf("after one step: stops %v resumes %v", r.h.outsideStops, r.h.resumes)
	}
	if !strings.Contains(r.h.notice, "Restarting b (2 of 3)") || next == nil {
		t.Errorf("notice %q", r.h.notice)
	}
}

func TestRestartOneFailureNeverStopsTheRest(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("a", 1001), restartRow("b", 1002), restartRow("c", 1003), restartRow("d", 1004)}
	r.h.outsideStopErrs = map[int]error{1002: errors.New("two running sessions are in that conversation")}
	r.h.resumeErrByName = map[string]error{"t-c": errors.New("the agent did not start: tmux is gone")}
	r.beginRestart(t)
	r.press(t, "y")
	if len(r.h.outsideStops) != 4 {
		t.Errorf("stops = %v, want all four tried", r.h.outsideStops)
	}
	var started []string
	for _, c := range r.h.keeps {
		started = append(started, strings.TrimPrefix(c.Name, "t-"))
	}
	if want := []string{"a", "c", "d"}; !reflect.DeepEqual(started, want) {
		t.Errorf("started %v, want %v (b was refused before any start)", started, want)
	}
	for _, want := range []string{"Restarted 2 of 4", "b (not stopped: two running sessions", "c (stopped but did not start again (the agent did not start: tmux is gone)"} {
		if !strings.Contains(r.h.notice, want) {
			t.Errorf("final notice lacks %q: %q", want, r.h.notice)
		}
	}
	if r.st.AgentFoldOpen() {
		t.Error("the pane stayed open")
	}
}

func TestRestartSkipsAnAgentWhoseLaunchCannotBeRead(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("good", 101), restartRow("odd", 102)}
	r.h.launchWhy = map[int]string{102: "can't read how it was started"}
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 1 || r.st.fold.Restart.Items[0].Row.Name != "good" {
		t.Fatalf("items = %+v", r.st.fold.Restart.Items)
	}
	if view := r.st.AgentFoldView(); !strings.Contains(view, "odd (Proj X): can't read how it was started") {
		t.Errorf("the reason is not in the pane:\n%s", view)
	}
	r.press(t, "y")
	for _, c := range r.h.outsideStops {
		if c.PID == 102 {
			t.Error("the agent that could not be read was stopped")
		}
	}
}

// :restart's plan leaves out the workers of a lead it does not list (a
// session in one of the owner's own terminals, which this Arbor can't open):
// they are that session's business. A listed lead's workers are still
// counted as left alone. Only the plan does this: the rows stay for every
// other command.
func TestRestartLeavesOutTheWorkersOfALeadItDoesNotList(t *testing.T) {
	r := newFoldRig(t, true)
	lead := restartRow("lead", 101)
	mine := RestartRow{Key: "worker:lead:w1", Name: "w1", ProjectID: "px", Project: "Proj X", Worker: true, LeadKey: lead.Key, State: "working"}
	theirs := RestartRow{Key: "worker:term:t1", Name: "t1", ProjectID: "px", Project: "Proj X", Worker: true, LeadKey: "claude:term", State: "working"}
	r.h.restartRows = []RestartRow{lead, mine, theirs}
	r.beginRestart(t)
	if got := r.st.fold.Restart.Workers; got != 1 {
		t.Errorf("crew workers left alone = %d, want only the listed lead's 1", got)
	}
	// :restart on the project's heading leaves them out the same way.
	r2 := newFoldRig(t, true)
	r2.h.restartRows, r2.h.polled = []RestartRow{lead, mine, theirs}, true
	drain(t, r2.st, r2.st.beginRestartProject("px", "Proj X", false))
	if r2.st.fold == nil || r2.st.fold.Restart.Workers != 1 {
		t.Errorf("the project's restart: fold %+v, notice %q", r2.st.fold, r2.h.notice)
	}
}
