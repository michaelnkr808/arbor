package agentsview

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/notify"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests check leads and their workers in the Agents view (agents_crew.go)
// with a fake Host. The crew data is put into the State by hand, or arrives
// through handlePoll the way a real poll delivers it.

func keyEnter() tea.KeyMsg         { return tea.KeyMsg{Type: tea.KeyEnter} }
func keyRunes(k string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)} }

// worker builds a crew.Worker.
func worker(id, description string, finished bool, report crew.Report) crew.Worker {
	return crew.Worker{ID: id, Description: description, AgentType: "general-purpose", Finished: finished, SpawnDepth: 1, Report: report}
}

func blockedReport(id, question string) crew.Report {
	return crew.Report{Status: crew.ReportBlocked, Question: question, ID: id}
}

var doneReport = crew.Report{Status: crew.ReportDone, ID: "done-1"}

// withCrew lists a lead session in the open project with these workers.
func withCrew(s *State, alpha workspace.Project, id string, state claudecode.State, workers ...crew.Worker) {
	place(s, map[string]workspace.Project{id: alpha}, session(id, state))
	s.agents.Crews = map[string]crew.Lead{id: {Workers: workers}}
}

// rowNames lists the names of all rows in order.
func rowNames(s *State) []string {
	var out []string
	for _, r := range s.AgentRows() {
		out = append(out, r.Name)
	}
	return out
}

func findRow(t *testing.T, s *State, key string) Row {
	t.Helper()
	for _, r := range s.AgentRows() {
		if r.Key == key {
			return r
		}
	}
	t.Fatalf("no row %q in %q", key, rowNames(s))
	return Row{}
}

// openCrew opens a lead's workers line, as Enter on it does.
func openCrew(s *State, leadKey string) {
	if s.agents.CrewOpen == nil {
		s.agents.CrewOpen = map[string]bool{}
	}
	s.agents.CrewOpen[leadKey] = true
}

func hasRow(s *State, key string) bool {
	for _, r := range s.AgentRows() {
		if r.Key == key {
			return true
		}
	}
	return false
}

func indexOf(list []string, want string) int {
	for i, v := range list {
		if v == want {
			return i
		}
	}
	return -1
}

func containsName(names []string, part string) bool {
	for _, n := range names {
		if strings.Contains(n, part) {
			return true
		}
	}
	return false
}

func TestWorkersNestUnderTheirLeadFoldedByDefault(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle,
		worker("w1", "write docs", false, crew.Report{}),
		worker("w2", "fix bug", true, doneReport))
	if hasRow(s, "worker:L1:w1") {
		t.Fatal("workers should be folded away by default")
	}
	lead := findRow(t, s, "claude:L1")
	if lead.Name != "L1" {
		t.Errorf("lead name = %q, the worker count lives on its own line now", lead.Name)
	}
	line := findRow(t, s, "workers:claude:L1")
	if !line.WorkersGroup || line.Name != MarkFolded+" 1 worker" {
		t.Errorf("workers line = %q, want a folded mark and the live count", line.Name)
	}
	// The heading still counts agents, not workers.
	for _, r := range s.AgentRows() {
		if r.Head && r.ProjectID == alpha.ID && !strings.HasPrefix(r.Summary, "1 agent") {
			t.Errorf("heading summary = %q, want 1 agent", r.Summary)
		}
	}

	// Open them with zo while the cursor is on the lead.
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	if findRow(t, s, "workers:claude:L1").Name != MarkOpen+" 1 worker" {
		t.Error("the line should show the open mark")
	}
	// The running worker shows; the DONE one is folded into "1 finished" until
	// that row is opened.
	if hasRow(s, "worker:L1:w2") {
		t.Fatal("a finished worker should be behind the finished row")
	}
	group := findRow(t, s, "finished:claude:L1")
	if !group.FinishedGroup || !strings.Contains(group.Name, "1 finished") || !strings.HasPrefix(group.Name, MarkFolded) {
		t.Errorf("finished row = %q", group.Name)
	}
	s.agents.CursorKey = group.Key
	s.Fold("o")
	run, done := findRow(t, s, "worker:L1:w1"), findRow(t, s, "worker:L1:w2")
	if !run.Worker || run.State != "running" || done.State != "DONE" {
		t.Errorf("states = %q, %q", run.State, done.State)
	}
	if !strings.Contains(run.Name, "write docs") || !strings.Contains(run.Title, "general-purpose") {
		t.Errorf("worker row = %+v", run.AgentRow)
	}
	names := rowNames(s)
	leadAt, runAt, doneAt := indexOf(names, findRow(t, s, "claude:L1").Name), indexOf(names, run.Name), indexOf(names, done.Name)
	groupAt := indexOf(names, findRow(t, s, "finished:claude:L1").Name)
	lineAt := indexOf(names, findRow(t, s, "workers:claude:L1").Name)
	if leadAt < 0 || lineAt != leadAt+1 || runAt != leadAt+2 || groupAt != leadAt+3 || doneAt != leadAt+4 {
		t.Errorf("order = %q: the workers line follows the lead, then running workers, then the finished row and what it holds", names)
	}
	// The project is still open.
	if s.agents.Folded[alpha.ID] {
		t.Error("zo on a lead must not touch the project's fold")
	}

	// zc from a worker closes the lead's workers and lands on the lead.
	s.agents.CursorKey = "worker:L1:w2"
	s.Fold("c")
	if hasRow(s, "worker:L1:w1") {
		t.Error("zc should hide the workers")
	}
	if row, ok := s.CursorRow(); !ok || row.Key != "workers:claude:L1" {
		t.Errorf("cursor = %+v, want the workers line", row)
	}
	// With the workers closed already, zc and za fold the project instead.
	s.agents.CursorKey = "claude:L1"
	s.Fold("c")
	if !s.agents.Folded[alpha.ID] {
		t.Error("zc on a closed crew should fold the project")
	}
	s.Fold("a")
	if s.agents.Folded[alpha.ID] {
		t.Error("za on a closed crew should toggle the project (open again)")
	}
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	if !hasRow(s, "worker:L1:w1") {
		t.Error("zo should open the workers again")
	}

	// From the project heading the keys still fold the project.
	s.agents.CursorKey = "head:" + alpha.ID
	s.Fold("c")
	if !s.agents.Folded[alpha.ID] {
		t.Error("zc on the heading should fold the project")
	}
}

func TestRightPaneOnABlockedWorkerShowsItsQuestion(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, worker("w1", "pick color", true, blockedReport("r1", "which color?")))
	openCrew(s, "claude:L1")
	s.agents.CursorKey = "worker:L1:w1"
	pane := s.agentsDetail(100, 30)
	for _, want := range []string{"pick color", "BLOCKED", "which color?", "answer it in the lead (Enter jumps there)", "general-purpose"} {
		if !strings.Contains(pane, want) {
			t.Errorf("worker pane lacks %q:\n%s", want, pane)
		}
	}
	// The lead's pane says what is blocked.
	s.agents.CursorKey = "claude:L1"
	lead := s.agentsDetail(100, 30)
	if !strings.Contains(lead, "pick color blocked") || !strings.Contains(lead, "which color?") {
		t.Errorf("lead pane lacks the blocked worker:\n%s", lead)
	}
}

func TestWorkerWorktreeRowsAreMatchedNotDuplicated(t *testing.T) {
	s, _, alpha, _ := newState(t)
	dir := filepath.Join(alpha.Path, ".claude", "worktrees", "agent-w1")
	other := filepath.Join(alpha.Path, ".claude", "worktrees", "agent-zzz")
	withCrew(s, alpha, "L1", claudecode.StateIdle, worker("w1", "x", true, doneReport))
	s.agents.Worktrees = map[string][]WorkerWorktree{alpha.ID: {{Dir: dir, Branch: "worktree-agent-w1", Changed: 2, Known: true}, {Dir: other, Branch: "b", Known: true}}}
	s.agents.ShowWorktrees = true // :worktrees is on, so the leftover folders are listed
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	s.agents.FinishedOpen = map[string]bool{"claude:L1": true} // the DONE worker is behind the finished row

	if hasRow(s, "worktree:"+dir) {
		t.Error("a worktree that belongs to a listed worker must not be listed twice")
	}
	if !hasRow(s, "worktree:"+other) {
		t.Error("a worktree nobody claims must stay listed")
	}
	w := findRow(t, s, "worker:L1:w1")
	if w.Worktree != dir {
		t.Errorf("worker row worktree = %q, want %q (R reviews that folder)", w.Worktree, dir)
	}

	// Matching by the folder Claude Code recorded works too.
	s.agents.Crews["L1"] = crew.Lead{Workers: []crew.Worker{{ID: "other-id", Description: "y", Finished: true, WorktreePath: other}}}
	if hasRow(s, "worktree:"+other) {
		t.Error("worktreePath should match the folder")
	}
	// Without a crew both folders are listed again.
	s.agents.Crews = nil
	if !hasRow(s, "worktree:"+dir) || !hasRow(s, "worktree:"+other) {
		t.Error("with no crew the worktree rows come back")
	}
}

func TestAnUnreadableLeadShowsTheNoteWithTheVersion(t *testing.T) {
	s, _, alpha, _ := newState(t)
	place(s, map[string]workspace.Project{"L1": alpha}, session("L1", claudecode.StateIdle))
	s.agents.Crews = map[string]crew.Lead{"L1": {Err: os.ErrPermission}}

	if !containsName(rowNames(s), "can't read this lead's workers") {
		t.Errorf("rows %q lack the note", rowNames(s))
	}
	if containsName(rowNames(s), "Claude Code") {
		t.Error("with the version unknown the note must not mention it")
	}
	s.agents.CrewVersion = "2.1.322"
	if !containsName(rowNames(s), "can't read this lead's workers (Claude Code 2.1.322)") {
		t.Errorf("rows %q lack the note with the version", rowNames(s))
	}
	s.agents.CursorKey = "claude:L1"
	if pane := s.agentsDetail(100, 30); !strings.Contains(pane, "can't read this lead's workers (Claude Code 2.1.322)") {
		t.Errorf("lead pane lacks the note:\n%s", pane)
	}
	// The note is not a row the cursor can rest on.
	for _, r := range s.AgentRows() {
		if strings.Contains(r.Name, "can't read") && r.Selectable() {
			t.Error("the note must not be selectable")
		}
	}
}

// ---- polls and notifications ----

// pollWith delivers a poll that lists the sessions and the crews.
func pollWith(s *State, alpha workspace.Project, state claudecode.State, workers ...crew.Worker) {
	names := map[string]string{"L1": "L1"} // the lead is an agent in tmux
	if n, ok := s.agents.TmuxNames["L1"]; ok {
		names["L1"] = n
	}
	s.handlePoll(ClaudePollMsg{
		Sessions:  []claudecode.Session{session("L1", state)},
		Tmux:      tmuxResult{Ok: true, Names: names, Own: s.agents.OwnSession},
		Groups:    map[string]SessionGroup{"L1": {ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true}},
		Crews:     map[string]crew.Lead{"L1": {Workers: workers}},
		CrewsRead: true,
		At:        time.Now(),
	})
}

// captureEvents records every event the listeners are given.
func captureEvents(s *State) *[]common.AgentEvent {
	var got []common.AgentEvent
	s.AddListener(func(events []common.AgentEvent) { got = append(got, events...) })
	return &got
}

func TestABlockedReportNotifiesOncePerReport(t *testing.T) {
	s, _, alpha, _ := newState(t)
	got := captureEvents(s)

	// The first poll that reads the crews is the baseline: a report already
	// there makes no noise.
	pollWith(s, alpha, claudecode.StateIdle, worker("w1", "old one", true, blockedReport("r-old", "q?")))
	if len(*got) != 0 {
		t.Fatalf("baseline poll sent %+v", *got)
	}
	// A new worker blocks.
	both := []crew.Worker{worker("w1", "old one", true, blockedReport("r-old", "q?")), worker("w2", "new one", true, blockedReport("r-new", "which?"))}
	pollWith(s, alpha, claudecode.StateIdle, both...)
	if len(*got) != 1 {
		t.Fatalf("events = %+v, want one", *got)
	}
	ev := (*got)[0]
	// A blocked worker is its own kind (for the event hooks); its bell text is
	// the needs-you one it always was.
	if ev.Kind != common.EventBlocked || ev.Text != "L1 needs you (new one blocked)" || ev.Name != "L1" || ev.Worker != "new one" {
		t.Errorf("event = %+v", ev)
	}
	if strings.Contains(ev.Text, "which?") {
		t.Error("the notification must not carry the question")
	}
	// The same report on later polls: nothing more.
	pollWith(s, alpha, claudecode.StateIdle, both...)
	pollWith(s, alpha, claudecode.StateIdle, both...)
	if len(*got) != 1 {
		t.Errorf("a report was announced again: %+v", *got)
	}
	// A different report by the same worker is announced.
	again := []crew.Worker{both[0], worker("w2", "new one", true, blockedReport("r-newer", "and now?"))}
	pollWith(s, alpha, claudecode.StateIdle, again...)
	if len(*got) != 2 {
		t.Errorf("a new report should be announced: %+v", *got)
	}
}

func TestNotificationRulesApplyToBlockedWorkers(t *testing.T) {
	s, _, alpha, _ := newState(t)
	s.notify = notifyState{Notifier: &notify.Notifier{}, Now: time.Now, StartedAt: time.Now().Add(-time.Hour), Cfg: workspace.DefaultNotifyConfig()}
	pollWith(s, alpha, claudecode.StateIdle) // baseline
	blocked := worker("w1", "x", true, blockedReport("r1", "q?"))

	pollWith(s, alpha, claudecode.StateIdle, blocked)
	if len(s.notify.Pending) != 1 {
		t.Fatalf("pending = %+v, want the blocked worker's notice", s.notify.Pending)
	}

	// Muted lead: nothing is queued.
	s.notify.Pending = nil
	if _, err := s.host.Workspace().SetMuted("L1", true); err != nil {
		t.Fatal(err)
	}
	pollWith(s, alpha, claudecode.StateIdle, blocked, worker("w2", "y", true, blockedReport("r2", "q?")))
	if len(s.notify.Pending) != 0 {
		t.Errorf("a muted lead was announced: %+v", s.notify.Pending)
	}

	// The lead Arbor itself runs in: nothing is queued.
	if _, err := s.host.Workspace().SetMuted("L1", false); err != nil {
		t.Fatal(err)
	}
	s.agents.OwnSession = "arbor-pane"
	s.agents.TmuxNames = map[string]string{"L1": "arbor-pane"}
	pollWith(s, alpha, claudecode.StateIdle, blocked, worker("w2", "y", true, blockedReport("r2", "q?")), worker("w3", "z", true, blockedReport("r3", "q?")))
	if len(s.notify.Pending) != 0 {
		t.Errorf("the own session was announced: %+v", s.notify.Pending)
	}
}

// ---- what clears a blocked report, and what does not ----

func TestANewBlockedReportDoesNotReopenAFoldedCrewButTheLineCountsIt(t *testing.T) {
	s, _, alpha, _ := newState(t)
	pollWith(s, alpha, claudecode.StateIdle) // baseline
	a := worker("a", "A", true, blockedReport("ra", "which?"))
	pollWith(s, alpha, claudecode.StateIdle, a)
	if hasRow(s, "worker:L1:a") {
		t.Fatal("the line is closed by default, even with a blocked worker")
	}
	if line := findRow(t, s, "workers:claude:L1"); line.Name != MarkFolded+" 1 worker · 1 needs you" {
		t.Errorf("line = %q", line.Name)
	}
	pollWith(s, alpha, claudecode.StateIdle, a, worker("b", "B", true, blockedReport("rb", "and?")))
	if hasRow(s, "worker:L1:b") {
		t.Error("a new blocked report must not open the line")
	}
	if line := findRow(t, s, "workers:claude:L1"); line.Name != MarkFolded+" 2 workers · 2 needs you" {
		t.Errorf("line = %q", line.Name)
	}
}

func TestQuietDoesNotOverwriteNeedsYouBlocked(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateWorking, worker("a", "A", true, blockedReport("ra", "q?")))
	s.agents.TmuxNames = map[string]string{"L1": "tm"}
	s.agents.QuietAfter = time.Minute
	s.agents.Now = func() time.Time { return time.Now() }
	s.agents.Quiet = map[string]*quietTrack{"tm": {Marked: true, Changed: time.Now().Add(-time.Hour)}}
	row := findRow(t, s, "claude:L1")
	if !strings.HasPrefix(row.State, "needs you (A blocked)") || row.Rank != RankNeedsYou {
		t.Errorf("row = %q rank %v", row.State, row.Rank)
	}
}

func TestADoneWorkersPaneDropsTheAnswerHintAndShowsTheWorktree(t *testing.T) {
	s, _, alpha, _ := newState(t)
	dir := filepath.Join(alpha.Path, ".claude", "worktrees", "agent-w1")
	withCrew(s, alpha, "L1", claudecode.StateIdle, worker("w1", "x", true, doneReport))
	s.agents.Worktrees = map[string][]WorkerWorktree{alpha.ID: {{Dir: dir, Branch: "b", Changed: 3, Known: true}}}
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	s.agents.FinishedOpen = map[string]bool{"claude:L1": true}
	s.agents.CursorKey = "worker:L1:w1"
	pane := s.agentsDetail(100, 30)
	if strings.Contains(pane, "answer it in the lead") {
		t.Errorf("a DONE worker has nothing to answer:\n%s", pane)
	}
	for _, want := range []string{"3 changed files", ":review reviews this branch", "Worktree:"} {
		if !strings.Contains(pane, want) {
			t.Errorf("pane lacks %q:\n%s", want, pane)
		}
	}
}

func TestABlockedReportWritesNothingToTheDailyLog(t *testing.T) {
	s, h, alpha, _ := newState(t)
	pollWith(s, alpha, claudecode.StateIdle)
	pollWith(s, alpha, claudecode.StateIdle, worker("a", "A", true, blockedReport("ra", "secret question")))
	s.agents.CursorKey = "claude:L1"
	s.handleAgentsKey(keyEnter())
	s.Fold("o")
	if len(h.logs) != 0 {
		t.Errorf("the daily log got %q", h.logs)
	}
}

// ---- reading, in the poll command ----

// fakeClaudeVersion is a claude stand-in that prints a version and logs its
// arguments to the file calls names.
func fakeClaudeVersion(t *testing.T) (client *claudecode.Client, calls string) {
	t.Helper()
	calls = filepath.Join(t.TempDir(), "calls")
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\necho \"$@\" >> " + calls + "\necho '2.1.322 (Claude Code)'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	client = claudecode.New()
	client.Bin = bin
	return client, calls
}

func TestReadCrewsFillsThePollAndAsksTheVersionOnlyWhenNeeded(t *testing.T) {
	home := t.TempDir()
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "aaaaaaaa-0000-0000-0000-000000000001"
	subagents := filepath.Join(home, ".claude", "projects", crew.Slug(cwd), sessionID, "subagents")
	if err := os.MkdirAll(subagents, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(subagents, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("agent-w1.meta.json", `{"description":"count words","agentType":"general-purpose","spawnDepth":1}`)

	client, calls := fakeClaudeVersion(t)
	reader := crew.NewReader(home)
	msg := ClaudePollMsg{Sessions: []claudecode.Session{
		{ID: "L1", SessionID: sessionID, Cwd: cwd},
		{ID: "P1", SessionID: "no-crew", Cwd: cwd},
	}}
	readCrews(context.Background(), &msg, reader, client, true)
	if !msg.CrewsRead || len(msg.Crews) != 1 || len(msg.Crews["L1"].Workers) != 1 {
		t.Fatalf("msg crews = %+v", msg.Crews)
	}
	if msg.VersionAsked {
		t.Error("the version is only needed when a lead can't be read")
	}

	// Break the file: the lead is unreadable and the version is asked.
	write("agent-w1.meta.json", `{"description": `)
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(subagents, "agent-w1.meta.json"), old, old); err != nil {
		t.Fatal(err)
	}
	msg = ClaudePollMsg{Sessions: []claudecode.Session{{ID: "L1", SessionID: sessionID, Cwd: cwd}}}
	readCrews(context.Background(), &msg, reader, client, true)
	if msg.Crews["L1"].Err == nil || !msg.VersionAsked || msg.Version != "2.1.322" {
		t.Errorf("msg = %+v", msg)
	}
	if data, _ := os.ReadFile(calls); strings.Count(string(data), "--version") != 1 {
		t.Errorf("claude was asked %q", data)
	}
	// Not asked again once tried.
	msg = ClaudePollMsg{Sessions: []claudecode.Session{{ID: "L1", SessionID: sessionID, Cwd: cwd}}}
	readCrews(context.Background(), &msg, reader, client, false)
	if msg.VersionAsked {
		t.Error("the version was asked twice")
	}

	// And it lands in the State: the note carries it.
	s, _, alpha, _ := newState(t)
	place(s, map[string]workspace.Project{"L1": alpha}, session("L1", claudecode.StateIdle))
	s.takeInCrews(ClaudePollMsg{Crews: map[string]crew.Lead{"L1": {Err: os.ErrPermission}}, CrewsRead: true, Version: "2.1.322", VersionAsked: true})
	if !s.agents.VersionTried || !strings.Contains(s.crewErrorText(), "Claude Code 2.1.322") {
		t.Errorf("note = %q", s.crewErrorText())
	}
}

func TestNoHomeMeansNoCrewReading(t *testing.T) {
	s, h, _, _ := newState(t) // the fake host has no home folder
	if s.crewReaderNow() != nil {
		t.Error("with no home folder there is no reader")
	}
	h.home = t.TempDir()
	if s.crewReaderNow() == nil {
		t.Error("with a home folder there is a reader")
	}
}

// r on a BLOCKED worker row opens the answering box bound to the lead.
func TestRonABlockedWorkerRepliesIntoTheLead(t *testing.T) {
	r := newAnswerRig(t, idleClaudeScreen)
	s := r.s
	s.agents.Sessions[0].State = claudecode.StateIdle
	s.agents.Crews = map[string]crew.Lead{"s1": {Workers: []crew.Worker{
		worker("a", "build the parser", true, blockedReport("ra", "which option?")),
		worker("b", "docs", true, doneReport),
	}}}
	s.agents.FinishedOpen = map[string]bool{"claude:s1": true} // the DONE worker is behind the finished row
	openCrew(s, "claude:s1")
	s.agents.CursorKey = "worker:s1:b"
	if cmd, _ := r.key("r"); cmd != nil || !strings.Contains(r.h.notice, "blocked") {
		t.Errorf("r on a DONE worker: cmd %v, notice %q", cmd, r.h.notice)
	}
	r.setScreens(t, "_7", idleClaudeScreen, idleClaudeScreen, typedClaude("Re build the parser: use b"))
	s.agents.CursorKey = "worker:s1:a"
	cmd, _ := r.key("r")
	r.run(t, cmd)
	if !s.ReplyOpen() {
		t.Fatalf("the box did not open; notice %q", r.h.notice)
	}
	if pane := s.agentsDetail(100, 30); !strings.Contains(pane, "Reply to ag") {
		t.Errorf("the worker pane does not draw the box:\n%s", pane)
	}
	r.typeText("use b")
	cmd, _ = r.key("enter")
	r.run(t, cmd)
	got := r.typed()
	if len(got) != 2 || !strings.Contains(got[0], " -- Re build the parser: use b ; ") {
		t.Errorf("typed %q", got)
	}
}

// The version is asked once per run, through the State's own polls.
func TestTheVersionIsAskedOncePerRunThroughThePolls(t *testing.T) {
	home := t.TempDir()
	cwd, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "bbbbbbbb-0000-0000-0000-000000000002"
	subagents := filepath.Join(home, ".claude", "projects", crew.Slug(cwd), sessionID, "subagents")
	if err := os.MkdirAll(subagents, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := filepath.Join(subagents, "agent-w1.meta.json")
	if err := os.WriteFile(meta, []byte(`{"description": `), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(meta, old, old); err != nil {
		t.Fatal(err)
	}

	// A claude stand-in: it lists one session and prints a version.
	calls := filepath.Join(t.TempDir(), "calls")
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\necho \"$@\" >> " + calls + "\n" +
		"case \"$1\" in\n" +
		"  --version) echo '2.1.322 (Claude Code)' ;;\n" +
		"  agents) echo '[{\"id\":\"L1\",\"sessionId\":\"" + sessionID + "\",\"cwd\":\"" + cwd + "\",\"kind\":\"interactive\",\"state\":\"idle\",\"name\":\"lead\"}]' ;;\n" +
		"esac\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	client := claudecode.New()
	client.Bin = bin

	s, h, _, _ := newState(t)
	h.home = home
	s.EnableClaude(client)
	for i := 0; i < 3; i++ {
		cmd := s.pollNow()
		if cmd == nil {
			t.Fatalf("poll %d did not start", i)
		}
		msg, ok := cmd().(ClaudePollMsg)
		if !ok || msg.Err != nil {
			t.Fatalf("poll %d: %+v", i, msg)
		}
		s.handlePoll(msg)
	}
	data, _ := os.ReadFile(calls)
	if n := strings.Count(string(data), "--version"); n != 1 {
		t.Errorf("claude --version ran %d times over 3 polls, want 1:\n%s", n, data)
	}
	if got := s.crewErrorText(); got != "can't read this lead's workers (Claude Code 2.1.322)" {
		t.Errorf("note = %q", got)
	}
}

// Enter on a worker moves the cursor to its lead and shows the lead (an agent
// in tmux) beside Arbor.
func TestEnterOnAWorkerJumpsToItsLead(t *testing.T) {
	r, fs := liveRig(t)
	fs.outcome = tmuxdesk.Shown
	a := &r.s.agents
	a.Crews = map[string]crew.Lead{"s1": {Workers: []crew.Worker{worker("w1", "x", true, blockedReport("r1", "q?"))}}}
	openCrew(r.s, "claude:s1")
	a.CursorKey = "worker:s1:w1"
	r.s.handleAgentsKey(keyEnter())
	if row, _ := r.s.CursorRow(); row.Key != "claude:s1" {
		t.Errorf("cursor on %q, want the lead", row.Key)
	}
	if len(fs.toggles) != 1 || fs.toggles[0].PaneID != "%7" {
		t.Errorf("toggles %+v, notice %q: want the lead's own pane shown", fs.toggles, r.h.notice)
	}
}

func TestABlockedWorkerMakesTheLeadNeedYouAndShowsOnItsLine(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle,
		worker("w1", "pick color", true, blockedReport("r1", "which color?")),
		worker("w2", "other", false, crew.Report{}))
	// A busier neighbour that would otherwise sort first.
	s.agents.Sessions = append([]claudecode.Session{session("A0", claudecode.StateWorking)}, s.agents.Sessions...)
	s.agents.Groups["A0"] = SessionGroup{ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true}

	lead := findRow(t, s, "claude:L1")
	if lead.State != "needs you (pick color blocked)" || !lead.Warn || lead.Rank != RankNeedsYou {
		t.Errorf("lead row = %q warn=%v rank=%v", lead.State, lead.Warn, lead.Rank)
	}
	if hasRow(s, "worker:L1:w1") {
		t.Error("a blocked worker must not open the line by itself")
	}
	if line := findRow(t, s, "workers:claude:L1"); line.Name != MarkFolded+" 2 workers · 1 needs you" || line.Dim {
		t.Errorf("line = %q dim=%v", line.Name, line.Dim)
	}
	openCrew(s, "claude:L1")
	blocked := findRow(t, s, "worker:L1:w1")
	if blocked.State != "BLOCKED" || !blocked.Warn {
		t.Errorf("worker row = %+v", blocked.AgentRow)
	}
	names := rowNames(s)
	if indexOf(names, lead.Name) > indexOf(names, findRow(t, s, "claude:A0").Name) {
		t.Errorf("the lead that needs you should sort first: %q", names)
	}
	if indexOf(names, blocked.Name) > indexOf(names, findRow(t, s, "worker:L1:w2").Name) {
		t.Errorf("the blocked worker should come first: %q", names)
	}
	if s.NeedYou() != 1 {
		t.Errorf("NeedYou = %d, want 1", s.NeedYou())
	}
	for _, r := range s.AgentRows() {
		if r.Head && r.ProjectID == alpha.ID && !strings.Contains(r.Summary, "needs you") {
			t.Errorf("heading summary = %q", r.Summary)
		}
	}
}

func TestTerminalLeadsDoNotCountAsNeedingYou(t *testing.T) {
	s, _, alpha, _ := newState(t)
	withCrew(s, alpha, "L1", claudecode.StateIdle, worker("w1", "x", true, blockedReport("r1", "q?")))
	s.agents.Sessions[0].Kind = claudecode.KindInteractive // one of the owner's own terminals
	s.agents.TmuxNames = nil                               // ... not in a tmux session
	if s.NeedYou() != 0 {
		t.Errorf("NeedYou = %d, want 0 for a terminal session", s.NeedYou())
	}
}

func TestNothingTheLeadOrAnotherWorkerDoesClearsABlockedReport(t *testing.T) {
	s, _, alpha, _ := newState(t)
	pollWith(s, alpha, claudecode.StateIdle) // baseline
	a := worker("a", "A", true, blockedReport("ra", "which?"))
	pollWith(s, alpha, claudecode.StateIdle, a)
	if s.NeedYou() != 1 {
		t.Fatalf("NeedYou = %d, want 1", s.NeedYou())
	}
	// Another worker's DONE wakes the lead up.
	b := worker("b", "B", true, doneReport)
	pollWith(s, alpha, claudecode.StateWorking, a, b)
	if s.NeedYou() != 1 {
		t.Errorf("a second worker's DONE cleared A's question: NeedYou = %d", s.NeedYou())
	}
	// The lead goes idle, then works again.
	pollWith(s, alpha, claudecode.StateIdle, a, b)
	pollWith(s, alpha, claudecode.StateWorking, a, b)
	pollWith(s, alpha, claudecode.StateIdle, a, b)
	if s.NeedYou() != 1 {
		t.Errorf("the lead's own activity cleared the question: NeedYou = %d", s.NeedYou())
	}
	// The lead asks for a permission and you approve it.
	pollWith(s, alpha, claudecode.StateNeedsYou, a, b)
	pollWith(s, alpha, claudecode.StateWorking, a, b)
	if s.NeedYou() != 1 {
		t.Errorf("approving a permission cleared the question: NeedYou = %d", s.NeedYou())
	}
	if row := findRow(t, s, "claude:L1"); !row.Warn || !strings.HasPrefix(row.State, "needs you (A blocked)") {
		t.Errorf("lead row = %q warn=%v", row.State, row.Warn)
	}
}

// handled is a worker whose BLOCKED report the lead has answered (the crew
// reader found a lead turn that ended after the report reached it).
func handled(w crew.Worker) crew.Worker { w.Handled = true; return w }

func TestALeadReplyAfterTheReportClearsIt(t *testing.T) {
	s, _, alpha, _ := newState(t)
	pollWith(s, alpha, claudecode.StateIdle) // baseline
	a := worker("a", "A", true, blockedReport("ra", "which?"))
	pollWith(s, alpha, claudecode.StateWorking, a)
	if s.NeedYou() != 1 {
		t.Fatalf("before the lead replied: NeedYou = %d, want 1", s.NeedYou())
	}
	pollWith(s, alpha, claudecode.StateIdle, handled(a))
	if s.NeedYou() != 0 {
		t.Errorf("after the lead replied: NeedYou = %d, want 0", s.NeedYou())
	}
	if line := findRow(t, s, "workers:claude:L1"); strings.Contains(line.Name, "need") {
		t.Errorf("line still counts it: %q", line.Name)
	}
	if lead := findRow(t, s, "claude:L1"); lead.Warn || strings.Contains(lead.State, "blocked") {
		t.Errorf("lead row = %q warn=%v", lead.State, lead.Warn)
	}
	openCrew(s, "claude:L1")
	if w := findRow(t, s, "worker:L1:a"); w.State != "BLOCKED" || w.Warn {
		t.Errorf("worker row = %q warn=%v, want BLOCKED without the warning", w.State, w.Warn)
	}
}

func TestAReportTheLeadHadAnsweredBeforeArborStartedDoesNotCount(t *testing.T) {
	s, _, alpha, _ := newState(t)
	got := captureEvents(s)
	pollWith(s, alpha, claudecode.StateIdle, handled(worker("a", "A", true, blockedReport("ra", "which?"))))
	if s.NeedYou() != 0 || len(*got) != 0 {
		t.Errorf("NeedYou = %d, events %+v; want 0 and none", s.NeedYou(), *got)
	}
	if lead := findRow(t, s, "claude:L1"); lead.Warn {
		t.Errorf("lead row warns: %q", lead.State)
	}
}

func TestJumpingToTheLeadClearsTheReport(t *testing.T) {
	for _, from := range []string{"claude:L1", "worker:L1:a"} {
		s, _, alpha, _ := newState(t)
		pollWith(s, alpha, claudecode.StateIdle)
		pollWith(s, alpha, claudecode.StateIdle, worker("a", "A", true, blockedReport("ra", "which?")))
		openCrew(s, "claude:L1") // a worker row is only there while the line is open
		s.agents.CursorKey = from
		s.handleAgentsKey(keyEnter())
		if s.NeedYou() != 0 {
			t.Errorf("enter on %s: NeedYou = %d, want 0", from, s.NeedYou())
		}
		// The worker row still says BLOCKED, the lead no longer warns.
		s.agents.CursorKey = "claude:L1"
		s.Fold("o")
		if w := findRow(t, s, "worker:L1:a"); w.State != "BLOCKED" || w.Warn {
			t.Errorf("worker row = %q warn=%v", w.State, w.Warn)
		}
		if lead := findRow(t, s, "claude:L1"); lead.Warn || strings.Contains(lead.State, "blocked") {
			t.Errorf("lead row = %q warn=%v", lead.State, lead.Warn)
		}
		// A new report is a new question.
		pollWith(s, alpha, claudecode.StateIdle, worker("a", "A", true, blockedReport("ra2", "again?")))
		if s.NeedYou() != 1 {
			t.Errorf("a new report should count: NeedYou = %d", s.NeedYou())
		}
	}
}

func TestAWorkerThatResumesClearsItsReport(t *testing.T) {
	s, _, alpha, _ := newState(t)
	pollWith(s, alpha, claudecode.StateIdle)
	pollWith(s, alpha, claudecode.StateIdle, worker("a", "A", true, blockedReport("ra", "which?")))
	if s.NeedYou() != 1 {
		t.Fatalf("NeedYou = %d", s.NeedYou())
	}
	// The files no longer carry a report: it is running again.
	pollWith(s, alpha, claudecode.StateIdle, worker("a", "A", false, crew.Report{}))
	if s.NeedYou() != 0 {
		t.Errorf("NeedYou = %d after the worker resumed", s.NeedYou())
	}
	if len(s.agents.CrewReports) != 0 {
		t.Errorf("the forgotten report is still tracked: %v", s.agents.CrewReports)
	}
}

func TestEndedLeadsReportsNeverCountAndLiveOnesCountSilently(t *testing.T) {
	for _, ended := range []claudecode.State{claudecode.StateDone, claudecode.StateStopped, claudecode.StateFailed} {
		s, _, alpha, _ := newState(t)
		got := captureEvents(s)
		pollWith(s, alpha, ended, worker("a", "A", true, blockedReport("ra", "which?")))
		if s.NeedYou() != 0 || len(*got) != 0 {
			t.Errorf("%s lead: NeedYou = %d, events %+v", ended, s.NeedYou(), *got)
		}
		if row := findRow(t, s, "claude:L1"); row.Warn {
			t.Errorf("%s lead row warns: %+v", ended, row.AgentRow)
		}
		// A lead that is not listed at all has no row and no count either.
		s.handlePoll(ClaudePollMsg{Sessions: []claudecode.Session{session("other", claudecode.StateIdle)}, Crews: map[string]crew.Lead{"L1": {Workers: []crew.Worker{worker("a", "A", true, blockedReport("ra", "q"))}}}, CrewsRead: true, At: time.Now()})
		if s.NeedYou() != 0 {
			t.Errorf("an unlisted lead counted: %d", s.NeedYou())
		}
	}
	// A live lead's open report counts at startup, with no notification.
	s, _, alpha, _ := newState(t)
	got := captureEvents(s)
	pollWith(s, alpha, claudecode.StateIdle, worker("a", "A", true, blockedReport("ra", "which?")))
	if s.NeedYou() != 1 || len(*got) != 0 {
		t.Errorf("live lead at startup: NeedYou = %d, events %+v", s.NeedYou(), *got)
	}
}

func TestADeeperWorkerNeverMakesTheLeadNeedYou(t *testing.T) {
	s, _, alpha, _ := newState(t)
	got := captureEvents(s)
	pollWith(s, alpha, claudecode.StateIdle)
	deep := worker("d", "deep", true, blockedReport("rd", "q?"))
	deep.SpawnDepth = 2
	pollWith(s, alpha, claudecode.StateIdle, deep)
	if s.NeedYou() != 0 || len(*got) != 0 {
		t.Errorf("NeedYou = %d, events %+v", s.NeedYou(), *got)
	}
	// It is still listed, further indented, and marked BLOCKED.
	s.agents.CursorKey = "claude:L1"
	s.Fold("o")
	row := findRow(t, s, "worker:L1:d")
	if row.State != "BLOCKED" || row.Warn || row.Indent != "    ↳ " {
		t.Errorf("deep worker row = %+v", row.AgentRow)
	}
	// A worker with no depth given counts as depth one.
	flat := worker("f", "flat", true, blockedReport("rf", "q?"))
	flat.SpawnDepth = 0
	pollWith(s, alpha, claudecode.StateIdle, flat)
	if s.NeedYou() != 1 {
		t.Errorf("NeedYou = %d for a worker with no depth", s.NeedYou())
	}
}
