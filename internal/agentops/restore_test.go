package agentops

import (
	"context"
	"errors"
	tea "github.com/charmbracelet/bubbletea"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// These tests cover restore.go: an agent Arbor started is matched by its
// process (so /clear does not split it), what a restore needs is saved only
// when it changes, a restart turns its node into a "stopped by a restart" row,
// and R (y/n) or w brings it back with what was recorded.

// ownAgent adds the node of an agent Arbor started in tmux session name, pane
// %1, process 100, as a project-folder agent in dir.
func ownAgent(t *testing.T, h *fakeHost, name, listID, dir string) *tree.Node {
	t.Helper()
	n, err := h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.ClaudeName, n.Kept, n.AgentRuntime = listID, name, true, tree.RuntimeClaude
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.ClaudeCwd = name, "%1", 100, dir
	return n
}

// listedOwn is how the Agents view lists that agent: conversation conv, in
// pane %1, process 100 started at start.
func listedOwn(name, conv, start, dir string) AgentEntry {
	id := "term-" + conv
	return AgentEntry{Key: "claude:" + id, Runtime: tree.RuntimeClaude, ID: id, Name: name, State: "idle",
		TmuxName: name, PID: 100, ProcStart: start, SessionID: conv, Cwd: dir, Pane: "%1"}
}

func agentNodeCount(h *fakeHost) int {
	count := 0
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent {
			count++
		}
	}
	return count
}

// Item 1: /clear gives the agent a new conversation id, so the list keys it
// anew; it must stay one node, keep its worktree, and never end.
func TestClearKeepsOneNodeForAnAgentArborStarted(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "bright-moss", "term-old", "/w/bright-moss")
	n.WorktreePath, n.WorktreeBranch, n.ClaudeCwd = "/w/bright-moss", "arbor/bright-moss", ""
	polled(h, listedOwn("bright-moss", "old", "Sat Nov 14 10:00:00 2026", "/w/bright-moss"))
	st.SyncClaudeNodes(time.Now())
	for i := 0; i < 5; i++ { // /clear, then several polls
		polled(h, listedOwn("bright-moss", "new", "Sat Nov 14 10:00:00 2026", "/w/bright-moss"))
		st.SyncClaudeNodes(time.Now())
	}
	if c := agentNodeCount(h); c != 1 {
		t.Fatalf("%d agent nodes after /clear, want 1", c)
	}
	got := h.tree.Get(n.ID)
	if got.Status == tree.StatusKilled || got.ClaudeID != "term-new" || got.WorktreePath != "/w/bright-moss" || got.ResumeID != "new" {
		t.Errorf("node after /clear = %+v", got)
	}
	// /resume back to the first conversation: still the same node.
	polled(h, listedOwn("bright-moss", "old", "Sat Nov 14 10:00:00 2026", "/w/bright-moss"))
	st.SyncClaudeNodes(time.Now())
	if c := agentNodeCount(h); c != 1 || h.tree.Get(n.ID).ResumeID != "old" {
		t.Errorf("%d nodes, resume id %q after /resume", c, h.tree.Get(n.ID).ResumeID)
	}
}

// A process with the same pane and pid but another start time is not the agent.
func TestAnotherProcessInTheSamePaneIsNotTheAgent(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "term-a", "/p")
	n.Process.ClaudeStart = "Sat Nov 14 10:00:00 2026"
	polled(h, listedOwn("keen", "b", "Sun Nov 15 09:00:00 2026", "/p"))
	st.SyncClaudeNodes(time.Now())
	if got := h.tree.Get(n.ID); got.ClaudeID != "term-a" || got.ResumeID != "" {
		t.Errorf("a different process took the node: %+v", got)
	}
}

// Item 2: the conversation id, start time and folder are saved, and the file
// is written only when one of them changes.
func TestRestoreFactsAreSavedOnlyWhenTheyChange(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "term-a", "/p")
	polled(h, listedOwn("keen", "a", "S1", "/p"))
	st.SyncClaudeNodes(time.Now())
	if n.ResumeID != "a" || n.Process.ClaudeStart != "S1" || n.ClaudeCwd != "/p" {
		t.Fatalf("node = %+v", n)
	}
	saves := h.saves
	for i := 0; i < 3; i++ {
		st.SyncClaudeNodes(time.Now())
	}
	if h.saves != saves {
		t.Errorf("saved %d more times with nothing changed", h.saves-saves)
	}
	polled(h, listedOwn("keen", "b", "S1", "/p"))
	st.SyncClaudeNodes(time.Now())
	if n.ResumeID != "b" || h.saves != saves+1 {
		t.Errorf("resume id %q, saves %d (want one more)", n.ResumeID, h.saves-saves)
	}
}

// Item 2: what Arbor started the agent with is saved when it is first recorded.
func TestTheStartIsRecordedWithSkipModelAndFolder(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	e := listedOwn("keen", "a", "S1", "/p")
	e.StartedHere, e.StartedPane, e.StartedPID = true, "%1", 100
	e.StartedSkip, e.StartedModel, e.StartedDir = true, "opus", "/p"
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	n := nodeWithKey(t, h, e.Key)
	if n.Process.TmuxSession != "keen" || !n.SkipPermissions || n.AgentModel != "opus" || n.ClaudeCwd != "/p" || n.ResumeID != "a" {
		t.Errorf("node = %+v", n)
	}
	// A worktree agent's node has its tmux record from the start; the model
	// and skip are still saved, once.
	st, h = newState(t, newFakeProvider("x"))
	w := ownAgent(t, h, "calm", "term-c", "")
	w.WorktreePath = "/w/calm"
	e = listedOwn("calm", "c", "S1", "/w/calm")
	e.StartedHere, e.StartedPane, e.StartedPID, e.StartedModel = true, "%1", 100, "sonnet"
	polled(h, e)
	st.SyncClaudeNodes(time.Now())
	saves := h.saves
	st.SyncClaudeNodes(time.Now())
	if w.AgentModel != "sonnet" || w.SkipPermissions || w.ClaudeCwd != "" || h.saves != saves {
		t.Errorf("worktree node = %+v, %d more saves", w, h.saves-saves)
	}
}

// restartedRig is an Arbor that just started after a restart: the agent's node
// is on disk with its conversation, and nothing lists it.
func restartedRig(t *testing.T) (*State, *fakeHost, *tree.Node) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "term-a", t.TempDir())
	n.ResumeID, n.Process.ClaudeStart, n.AgentModel, n.SkipPermissions = "conv-a", "S1", "opus", true
	polled(h)
	return st, h, n
}

func syncTimes(st *State, times int) {
	for i := 0; i < times; i++ {
		st.SyncClaudeNodes(time.Now())
	}
}

// Item 3: an agent gone with a restart becomes "stopped by a restart", not
// ended; the ones you ended, paused or saw end stay as before.
func TestARestartStopsAnAgentInsteadOfEndingIt(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	if !n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Fatalf("node = %+v, notice %q", n, h.notice)
	}
	syncTimes(st, 5) // later polls leave it alone
	if !n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Errorf("a later poll ended it: %+v", n)
	}
	// Its pid now belongs to another process (a reused pid after a reboot).
	st, h, n = restartedRig(t)
	h.running = map[int]string{100: "S9"}
	syncTimes(st, 3)
	if !n.StoppedByRestart {
		t.Errorf("a reused pid was taken for the agent: %+v", n)
	}
}

func TestOnlyARestartCountsAsStoppedByRestart(t *testing.T) {
	for name, prep := range map[string]func(*fakeHost, *tree.Node){
		"ended by you":         func(_ *fakeHost, n *tree.Node) { n.EndedByYou = true },
		"no conversation id":   func(_ *fakeHost, n *tree.Node) { n.ResumeID = "" },
		"its process runs":     func(h *fakeHost, _ *tree.Node) { h.running = map[int]string{100: "S1"} },
		"pid running, unknown": func(h *fakeHost, n *tree.Node) { n.Process.ClaudeStart = ""; h.running = map[int]string{100: "S5"} },
		"ps not asked":         func(h *fakeHost, _ *tree.Node) { h.asked = map[int]bool{} },
		"an outside agent":     func(_ *fakeHost, n *tree.Node) { n.Outside = true },
	} {
		st, h, n := restartedRig(t)
		prep(h, n)
		syncTimes(st, 3)
		if n.StoppedByRestart {
			t.Errorf("%s: marked stopped by a restart", name)
		}
	}
	// ps gave no clean answer: neither marked nor ended; a later poll decides.
	st, h, n := restartedRig(t)
	h.asked = map[int]bool{}
	syncTimes(st, 6)
	if n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Errorf("no clean ps answer: %+v", n)
	}
	h.asked = nil // the next poll's ps answers
	syncTimes(st, 3)
	if !n.StoppedByRestart {
		t.Errorf("once ps answered: %+v", n)
	}
	// Paused: left alone entirely.
	st, _, n = restartedRig(t)
	n.Paused = true
	syncTimes(st, 3)
	if n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Errorf("paused: %+v", n)
	}
	// Seen alive by this run, then gone: it ended while Arbor watched.
	st, h, n = restartedRig(t)
	polled(h, listedOwn("keen", "conv-a", "S1", n.ClaudeCwd))
	st.SyncClaudeNodes(time.Now())
	polled(h)
	syncTimes(st, 3)
	if n.StoppedByRestart || n.Status != tree.StatusKilled {
		t.Errorf("seen alive then gone: %+v", n)
	}
}

// Item 4: R asks once; n changes nothing; y restores every one with what was
// recorded and records the new pane and process.
func TestRAsksOnceAndYRestoresWithWhatWasRecorded(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	other := ownAgent(t, h, "bright", "term-b", t.TempDir())
	other.ResumeID, other.StoppedByRestart = "conv-b", true

	drain(t, st, st.BeginRestoreAll())
	if !st.RestorePending() || !strings.HasPrefix(st.RestorePrompt(), "Restore 2 agents? y/n") {
		t.Fatalf("prompt %q", st.RestorePrompt())
	}
	drain(t, st, st.RestoreKey(keyOf("n")))
	if st.RestorePending() || len(h.restores) != 0 || !n.StoppedByRestart {
		t.Fatalf("n restored something: %v", h.restores)
	}

	drain(t, st, st.BeginRestoreAll())
	drain(t, st, st.RestoreKey(keyOf("y")))
	if len(h.restores) != 2 {
		t.Fatalf("restores = %+v, notice %q", h.restores, h.notice)
	}
	got := h.restores[0]
	if got.ID != "conv-a" || got.Dir != n.ClaudeCwd || got.Name != "keen" || got.Model != "opus" || !got.Skip ||
		got.OldPID != 100 || got.OldStart != "S1" {
		t.Errorf("spec = %+v", got)
	}
	if h.restores[1].Skip || h.restores[1].ID != "conv-b" {
		t.Errorf("second spec = %+v (skip is only repeated when recorded)", h.restores[1])
	}
	if n.StoppedByRestart || n.Process.TmuxPane != "%88" || n.Process.TmuxPID != 8888 || n.LiveKey != "tmux:keen" || n.Process.ClaudeStart != "" {
		t.Errorf("node after restore = %+v", n)
	}
	if len(h.noted) != 2 {
		t.Errorf("the Agents view was told of %d restores", len(h.noted))
	}
	// The restored agent is listed under its new process: the same node.
	polled(h, AgentEntry{Key: "claude:term-conv-a", Runtime: tree.RuntimeClaude, ID: "term-conv-a", Name: "keen",
		State: "idle", TmuxName: "keen", PID: 8888, ProcStart: "S2", SessionID: "conv-a", Pane: "%88", Cwd: n.ClaudeCwd})
	st.SyncClaudeNodes(time.Now())
	if c := agentNodeCount(h); c != 2 || n.ClaudeID != "term-conv-a" || n.Process.ClaudeStart != "S2" {
		t.Errorf("%d nodes; node = %+v", c, n)
	}
}

// After an R of several agents the last line sums up the whole round, not
// just the last agent's own line: how many came back, how many of them
// started fresh, and which did not and why, short enough for a narrow screen.
func TestRSumsUpTheWholeRound(t *testing.T) {
	st, h, _ := restartedRig(t)
	syncTimes(st, 3)
	for _, name := range []string{"bright", "qs"} {
		o := ownAgent(t, h, name, "term-"+name, t.TempDir())
		o.ResumeID, o.StoppedByRestart = "conv-"+name, true
	}
	h.restoreResBy = map[string]RestoreResult{"qs": {Pane: tracking.Pane{Session: "qs", ID: "%7", First: tracking.Proc{PID: 7}}, Fresh: true}}
	h.restoreErrBy = map[string]error{"bright": errors.New("the agent did not start: boom")}
	drain(t, st, st.BeginRestoreAll())
	drain(t, st, st.RestoreKey(keyOf("y")))
	if len(h.restores) != 3 {
		t.Fatalf("restores = %d, notice %q", len(h.restores), h.notice)
	}
	want := "Restored 2 of 3 agents (1 started fresh: nothing to continue). Not restored: bright: the agent did not start: boom"
	if h.notice != want {
		t.Errorf("notice %q, want %q", h.notice, want)
	}
	// All restored: the count alone.
	st2, h2, _ := restartedRig(t)
	syncTimes(st2, 3)
	o := ownAgent(t, h2, "qs", "term-qs", t.TempDir())
	o.ResumeID, o.StoppedByRestart = "conv-qs", true
	h2.restoreResBy = map[string]RestoreResult{"qs": {Pane: tracking.Pane{Session: "qs", ID: "%7", First: tracking.Proc{PID: 7}}, Fresh: true}}
	drain(t, st2, st2.BeginRestoreAll())
	drain(t, st2, st2.RestoreKey(keyOf("y")))
	if h2.notice != "Restored 2 agents (1 started fresh: nothing to continue)." {
		t.Errorf("notice %q", h2.notice)
	}
}

// Item 4: w on one stopped agent restores just it; a failure keeps the row.
func TestWRestoresOneAndAFailureKeepsItsRow(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	h.restoreErr = errors.New("the saved session does not belong to this agent's folder")
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if !n.StoppedByRestart || !strings.Contains(h.notice, "Not restored keen") {
		t.Fatalf("after a failure: %+v notice %q", n, h.notice)
	}
	h.restoreErr = nil
	h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: "keen-2", ID: "%9", First: tracking.Proc{PID: 9}}}
	drain(t, st, st.PauseOrResume())
	if n.StoppedByRestart || n.Process.TmuxSession != "keen-2" || !strings.Contains(h.notice, "runs as keen-2") {
		t.Errorf("after w: %+v notice %q", n, h.notice)
	}
	if len(h.restores) != 2 {
		t.Errorf("restores = %d", len(h.restores))
	}
}

// An agent with no transcript comes back started fresh: the notice says so,
// its row is no longer stopped, its record follows the new process, and the
// outcome is logged once.
func TestARestoreStartedFreshSaysSoAndLogsOnce(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: "keen", ID: "%9", First: tracking.Proc{PID: 9}}, Fresh: true}
	h.events = nil
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if n.StoppedByRestart || n.Process.TmuxSession != "keen" || n.Process.TmuxPID != 9 || n.Process.TmuxPane != "%9" {
		t.Fatalf("after w: %+v", n)
	}
	if n.ResumeID != "" || !slices.Contains(n.PrevResumeIDs, "conv-a") {
		t.Errorf("the empty conversation was not set aside: %q %q", n.ResumeID, n.PrevResumeIDs)
	}
	if !strings.Contains(h.notice, "started fresh: it had no conversation to continue") {
		t.Errorf("notice %q", h.notice)
	}
	logged := 0
	for _, e := range h.events {
		if strings.Contains(e, "keen") {
			logged++
			if !strings.Contains(e, "started fresh") {
				t.Errorf("log line %q", e)
			}
		}
	}
	if logged != 1 {
		t.Errorf("logged %d times: %q", logged, h.events)
	}
	// Nothing is left to restore: a second w finds no stopped agent.
	if len(st.RestoreNodes()) != 0 {
		t.Errorf("still offered: %d", len(st.RestoreNodes()))
	}
}

// A conversation with no transcript starts fresh under a NEW id the restore
// makes (never the one given before): the record takes the new id as its
// conversation (and as the id Arbor gave) at once, the empty one set aside.
func TestARestoreStartedFreshRecordsItsNewID(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	was := WatchFreshStart
	t.Cleanup(func() { WatchFreshStart = was })
	WatchFreshStart = func(context.Context, func(context.Context, int) (string, string), int, string) error {
		return nil
	}
	n.ResumeID, n.GivenID = "conv-a", "conv-a"
	const fresh = "0f8fad5b-d9cb-469f-a165-70867728950e"
	h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: "keen", ID: "%9", First: tracking.Proc{PID: 9}}, Fresh: true, NewID: fresh}
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if len(h.restores) != 1 || len(h.restores[0].FreshID) != 36 || h.restores[0].FreshID == "conv-a" {
		t.Fatalf("restores %+v", h.restores)
	}
	if n.StoppedByRestart || n.ResumeID != fresh || n.GivenID != fresh || !slices.Contains(n.PrevResumeIDs, "conv-a") {
		t.Errorf("the record after w: resume %q given %q prev %q stopped %v", n.ResumeID, n.GivenID, n.PrevResumeIDs, n.StoppedByRestart)
	}
}

// A fresh start whose claude ends right after it started (a person's /exit
// looks the same as a claude that could not start) keeps its record: the
// watch never changes it, so it stays on the new conversation. The notice
// says only that it ended, and names w once the polls made its row a
// stopped row; no cause is guessed.
func TestARestoreWhoseNewConversationEndsAtOnceKeepsTheRecord(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	n.ResumeID = "conv-a"
	const fresh = "0f8fad5b-d9cb-469f-a165-70867728950e"
	h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: "keen", ID: "%9", First: tracking.Proc{PID: 9}}, Fresh: true, NewID: fresh}
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume()) // the stand-in pid 9 is gone (TestMain's ProcessGone)
	if n.StoppedByRestart || n.ResumeID != fresh || n.GivenID != fresh || !slices.Contains(n.PrevResumeIDs, "conv-a") {
		t.Errorf("the watch changed the record: resume %q given %q prev %q stopped %v", n.ResumeID, n.GivenID, n.PrevResumeIDs, n.StoppedByRestart)
	}
	if h.notice != "Restored keen, but its new conversation ended right after it started" {
		t.Errorf("notice %q", h.notice)
	}
	// The polls find it gone: never seen running this run, it is a stopped
	// row on the new conversation, and the notice names w.
	syncTimes(st, 3)
	if !n.StoppedByRestart || n.ResumeID != fresh {
		t.Fatalf("after the polls: stopped %v resume %q", n.StoppedByRestart, n.ResumeID)
	}
	drain(t, st, st.handleRestoreWatched(restoreWatchedMsg{NodeID: n.ID, Name: "keen", PID: 9, NewID: fresh, Err: errors.New("it ended right after it started")}))
	if h.notice != "Restored keen, but its new conversation ended right after it started; its row stays: w on it starts it again" {
		t.Errorf("notice %q", h.notice)
	}
	// A later look whose row is still undecided (the wait ran out) does not
	// set the same line again.
	h.notice = "something since"
	n.StoppedByRestart = false
	drain(t, st, st.handleRestoreWatched(restoreWatchedMsg{NodeID: n.ID, Name: "keen", PID: 9, NewID: fresh, Err: errors.New("it ended right after it started"), Waited: EndedRowWait}))
	if h.notice != "something since" {
		t.Errorf("the line was set again: %q", h.notice)
	}
	// Restored again meanwhile: the record is another start's, nothing is said.
	h.notice = "kept"
	n.StoppedByRestart, n.Process.TmuxPID = false, 10
	drain(t, st, st.handleRestoreWatched(restoreWatchedMsg{NodeID: n.ID, Name: "keen", PID: 9, NewID: fresh, Err: errors.New("it ended right after it started")}))
	if h.notice != "kept" {
		t.Errorf("notice %q", h.notice)
	}
}

// An R of several counts an agent whose new conversation ended right after
// it started as restored and names it; the round's summary waits for that
// answer, so it is not lost under the last agent's line.
func TestRCountsAFreshStartThatEndedAtOnce(t *testing.T) {
	was := WatchFreshStart
	t.Cleanup(func() { WatchFreshStart = was })
	WatchFreshStart = func(_ context.Context, _ func(context.Context, int) (string, string), pid int, _ string) error {
		if pid == 7 {
			return errors.New("it ended right after it started")
		}
		return nil
	}
	st, h, _ := restartedRig(t)
	syncTimes(st, 3)
	o := ownAgent(t, h, "qs", "term-qs", t.TempDir())
	o.ResumeID, o.StoppedByRestart = "conv-qs", true
	const fresh = "0f8fad5b-d9cb-469f-a165-70867728950e"
	h.restoreResBy = map[string]RestoreResult{"qs": {Pane: tracking.Pane{Session: "qs", ID: "%7", First: tracking.Proc{PID: 7}}, Fresh: true, NewID: fresh}}
	drain(t, st, st.BeginRestoreAll())
	drain(t, st, st.RestoreKey(keyOf("y")))
	if want := "Restored 2 agents (1 started fresh: nothing to continue). Ended right after it started: qs."; h.notice != want {
		t.Errorf("notice %q, want %q", h.notice, want)
	}
	if o.ResumeID != fresh || o.StoppedByRestart {
		t.Errorf("qs's record: resume %q stopped %v", o.ResumeID, o.StoppedByRestart)
	}
}

// A restored node is written to the session file before the list shows the
// agent again: an agent node with no id is not saved, and Arbor may switch
// projects before the next poll. An agent that lived as name-2 and came back
// under its plain name is not told it "runs as" something else.
func TestARestoredAgentIsSavedBeforeTheListShowsIt(t *testing.T) {
	st, h, n := restartedRig(t)
	n.Process.TmuxSession, n.AskedName = "keen-2", "keen" // asked as keen, given keen-2 by a clash
	syncTimes(st, 3)
	h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: "keen", ID: "%9", First: tracking.Proc{PID: 9}}, Reused: true}
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if n.StoppedByRestart || n.Process.TmuxSession != "keen" || strings.Contains(h.notice, "runs as") {
		t.Fatalf("after w: %+v notice %q", n, h.notice)
	}
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, h.tree.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.Nodes[n.ID]
	if got == nil || got.Process.TmuxSession != "keen" || got.Process.TmuxPID != 9 || got.ResumeID != "conv-a" || got.StoppedByRestart {
		t.Fatalf("saved node = %+v", got)
	}
	// Its id is the tmux key until the list shows it, not the old list id: the
	// conversation it continues may be a newer one, with another list id.
	if got.ClaudeID != "tmux:keen" {
		t.Errorf("saved id = %q", got.ClaudeID)
	}
}

// A restore is refused up front when no agent can start now.
func TestRIsRefusedWhenNothingCanStart(t *testing.T) {
	st, h, _ := restartedRig(t)
	syncTimes(st, 3)
	h.restoreWhy = "tmux wasn't found on PATH, so an agent can't start"
	drain(t, st, st.BeginRestoreAll())
	if st.RestorePending() || h.notice != h.restoreWhy {
		t.Errorf("pending %v notice %q", st.RestorePending(), h.notice)
	}
}

// A worktree agent's removed folder is put back before the restore.
func TestRestorePutsBackARemovedWorktree(t *testing.T) {
	r := newFoldRig(t, true)
	c := r.child
	c.ResumeID, c.StoppedByRestart = "sess-C1", true
	git(t, r.repo, "worktree", "remove", "--force", r.cwt)
	r.h.cursor = c.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.restores) != 1 || r.h.restores[0].Dir != r.cwt || !exists(r.cwt) {
		t.Fatalf("restores %+v notice %q", r.h.restores, r.h.notice)
	}
	if c.StoppedByRestart || !strings.Contains(r.h.notice, "put back") {
		t.Errorf("node %+v notice %q", c, r.h.notice)
	}
}

// listedAt is how the Agents view lists an agent in a given pane and process.
func listedAt(session, pane string, pid int, conv, start, dir string) AgentEntry {
	id := "term-" + conv
	return AgentEntry{Key: "claude:" + id, Runtime: tree.RuntimeClaude, ID: id, Name: session, State: "idle",
		TmuxName: session, PID: pid, ProcStart: start, SessionID: conv, Cwd: dir, Pane: pane}
}

// A resume starts a new process: the old one's start time must not stay on the
// node, or the agent is never recognised again. Pause, resume, /clear, then a
// new Arbor while it still runs: one node, never offered for a restore.
func TestAResumedAgentIsStillFollowedAfterClearAndARelaunch(t *testing.T) {
	r := newFoldRig(t, true)
	c := r.child
	c.Process.ClaudeStart = "S-old" // what the poll recorded for the process before the pause
	r.paused(t)
	r.pause(t) // w again: resume, in pane %77, process 7777
	if c.Paused || c.Process.TmuxPID != 7777 || c.Process.ClaudeStart != "" {
		t.Fatalf("after resume: %+v", c)
	}
	polled(r.h, listedAt("add-b", "%77", 7777, "sess-C1", "S-new", r.cwt))
	r.st.SyncClaudeNodes(time.Now())
	polled(r.h, listedAt("add-b", "%77", 7777, "sess-C2", "S-new", r.cwt)) // /clear
	syncTimes(r.st, 4)
	if c.ClaudeID != "term-sess-C2" || c.ResumeID != "sess-C2" || c.Process.ClaudeStart != "S-new" || c.Status == tree.StatusKilled {
		t.Fatalf("after /clear: %+v", c)
	}
	// A new Arbor (nothing seen alive yet) while the agent still runs.
	again := &State{}
	again.Start(r.h)
	r.h.running = map[int]string{7777: "S-new"}
	syncTimes(again, 5)
	if n := agentNodeCount(r.h); n != 1 || c.StoppedByRestart || c.Status == tree.StatusKilled || c.ClaudeID != "term-sess-C2" {
		t.Errorf("%d agent nodes after the relaunch; node %+v", n, c)
	}
	if again.RestoreNodes() != nil {
		t.Error("a running agent was offered for a restore")
	}
}

// An ended node is never matched by process, even when pane and pid agree.
func TestAnEndedNodeIsNotTakenByProcess(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "term-a", "/p")
	n.Status = tree.StatusKilled
	polled(h, listedOwn("keen", "b", "S1", "/p"))
	st.SyncClaudeNodes(time.Now())
	if n.ClaudeID != "term-a" || n.Status != tree.StatusKilled || agentNodeCount(h) != 2 {
		t.Errorf("ended node %+v; %d nodes", n, agentNodeCount(h))
	}
}

// A poll whose tmux call failed says nothing about the server. If the agent was
// last seen in such a poll and the next answer names the (same, running)
// server, an agent you exited normally ends; it is not offered for a restore.
func TestAnUnansweredTmuxCallNeverLooksLikeANewServer(t *testing.T) {
	st, h, n := restartedRig(t)
	h.server = "1794690686:80141"
	polled(h, listedOwn("keen", "conv-a", "S1", n.ClaudeCwd))
	st.SyncClaudeNodes(time.Now())
	h.serverUnknown = true // list-sessions failed this poll
	st.SyncClaudeNodes(time.Now())
	h.serverUnknown = false
	polled(h) // you quit Claude in its pane; the server still runs
	syncTimes(st, 3)
	if n.StoppedByRestart || n.Status != tree.StatusKilled {
		t.Errorf("exited normally: %+v", n)
	}
	// Seen only in polls where tmux never answered: no way to tell, so it ends.
	st, h, n = restartedRig(t)
	h.serverUnknown = true
	polled(h, listedOwn("keen", "conv-a", "S1", n.ClaudeCwd))
	st.SyncClaudeNodes(time.Now())
	h.serverUnknown, h.server = false, "1794690686:80141"
	polled(h)
	syncTimes(st, 3)
	if n.StoppedByRestart || n.Status != tree.StatusKilled {
		t.Errorf("never a known server: %+v", n)
	}
}

// tmux died while Arbor kept running: agents it saw alive are stopped by a
// restart (their server vanished), not ended.
func TestAnAgentWhoseTmuxServerVanishedIsStoppedByRestart(t *testing.T) {
	st, h, n := restartedRig(t)
	h.server = "1794690686:80141"
	polled(h, listedOwn("keen", "conv-a", "S1", n.ClaudeCwd))
	st.SyncClaudeNodes(time.Now())
	h.server = "" // no tmux server any more
	polled(h)
	syncTimes(st, 3)
	if !n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Errorf("server gone: %+v", n)
	}
	// The same server still running: it ended while Arbor watched.
	st, h, n = restartedRig(t)
	h.server = "1794690686:80141"
	polled(h, listedOwn("keen", "conv-a", "S1", n.ClaudeCwd))
	st.SyncClaudeNodes(time.Now())
	polled(h)
	syncTimes(st, 3)
	if n.StoppedByRestart || n.Status != tree.StatusKilled {
		t.Errorf("same server: %+v", n)
	}
}

// A worktree agent saved before the list showed it is known by its tmux key
// after a reload, and the listing adopts that same node.
func TestAnAgentSavedBeforeItWasListedIsAdoptedAfterAReload(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n, err := h.tree.AddAgentNode(tree.RootID, "calm", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime, n.WorktreePath = "tmux:calm", true, tree.RuntimeClaude, "/w/calm"
	n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "calm", "%3", 33
	polled(h, listedAt("calm", "%4", 44, "c1", "S1", "/w/calm")) // not provably its process
	st.SyncClaudeNodes(time.Now())
	if c := agentNodeCount(h); c != 1 || n.ClaudeID != "term-c1" {
		t.Errorf("%d nodes; node = %+v", c, n)
	}
}

// A refused line can name several agents ("bob, bwt of pB: ..." when another
// window holds pB): the round's count adds them all up, so 5 asked, 3
// restored and 2 refused reads "3 of 5", not "3 of 4".
func TestRSummaryCountsEveryAgentOfARefusedLine(t *testing.T) {
	st, h, _ := restartedRig(t)
	round := &restoreRound{left: 3}
	noop := func() tea.Msg { return nil }
	st.restoreNotice([]tea.Cmd{noop, noop, noop}, []string{"bob, bwt of pB: Another Arbor window is changing pB"}, 2, round)
	st.roundDone(restoreItem{Name: "a", Round: round}, "", true, false)
	st.roundDone(restoreItem{Name: "b", Round: round}, "", false, false)
	st.roundDone(restoreItem{Name: "c", Round: round}, "", false, false)
	want := "Restored 3 of 5 agents (1 started fresh: nothing to continue). Not restored: bob, bwt of pB: Another Arbor window is changing pB"
	if h.notice != want {
		t.Errorf("notice %q, want %q", h.notice, want)
	}
}

// The watch of a restore's new conversation records nothing (OnlyTells): the
// app does not count it as a change waiting for the project's lock.
func TestARestoreWatchOnlyTells(t *testing.T) {
	if !OnlyTells(restoreWatchedMsg{}) || OnlyTells(restoreDoneMsg{}) {
		t.Errorf("OnlyTells: watch %v, done %v", OnlyTells(restoreWatchedMsg{}), OnlyTells(restoreDoneMsg{}))
	}
}

// KeepSeen holds what the run saw of a node through a forget of it.
func TestKeepSeenHoldsWhatTheRunSawThroughAForget(t *testing.T) {
	var b Book
	b.seenAlive, b.seenServer = map[string]bool{"a": true, "b": true}, map[string]string{"a": "s1", "b": "s1"}
	put := b.KeepSeen(map[string]bool{"a": true})
	b.forget(map[string]bool{"a": true, "b": true})
	put()
	if !b.seenAlive["a"] || b.seenServer["a"] != "s1" || b.seenAlive["b"] {
		t.Errorf("seen %v servers %v", b.seenAlive, b.seenServer)
	}
}
