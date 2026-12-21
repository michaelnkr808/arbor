package agentops

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Pins of what Arbor does today with an agent record by its runtime word
// (the step where every "is this Codex?" asks internal/programs
// instead). The words are the ones a record can carry today: "" (a record
// made in memory before its word was set; the loader makes it "claude"),
// "claude" and "codex". These pass on main before the change and are not
// edited by it: the change must leave each answer as it is.

// pinWords are the runtime words a record carries today.
var pinWords = []string{"", tree.RuntimeClaude, tree.RuntimeCodex}

// kindCase is one listing against Arbor's record of an agent (tmux session
// keen, pane %1, pid 100 started at S1, conversation conv-a) whose runtime
// word is word. It runs six polls and answers whether the record follows the
// listing, how many agent nodes there are, and the record's status.
func kindCase(t *testing.T, word, c string) (follows bool, nodes int, status tree.NodeStatus) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	h.server = "srv"
	n := ownAgent(t, h, "keen", "term-conv-a", "/p")
	n.AgentRuntime, n.ResumeID = word, "conv-a"
	if word == tree.RuntimeCodex {
		n.ClaudeID = "keen" // a Codex agent's id is its tmux name
	}
	h.running = map[int]string{100: "S1"}
	switch c {
	case "legacy", "legacy unknown":
		// A record of an earlier build: session, pane and pid, no start time.
	case "adopted":
		n.Outside = true
		n.Process = tree.Process{ClaudePID: 100, ClaudeStart: "S1"}
	default:
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "keen", ID: "%1", First: tracking.Proc{PID: 100, Start: "S1"}}})
	}
	e := listedOwn("keen", "conv-a", "S1", "/p")
	other := func(pid int, start, pane, session string) {
		e.ID, e.Key = "term-"+c, "claude:term-"+c
		e.PID, e.ProcStart, e.Pane, e.TmuxName = pid, start, pane, session
		h.running[pid] = start
	}
	switch c {
	case "reused pid": // the recorded pid, another process's now, elsewhere
		other(100, "S9", "%9", "other")
	case "wrong pane":
		other(500, "S5", "%9", "other")
	case "other conversation":
		other(600, "S6", "%8", "x")
		e.SessionID = "conv-b"
	case "hand copy": // a claude --resume of its conversation in a plain terminal
		other(700, "S7", "", "")
		e.Outside = true
	case "adopted":
		e.Outside = true
	case "legacy unknown":
		h.running[100] = ""
		e.ProcStart = ""
	case "wrapped": // claude under the pane's shell (100), learned as the record's claude
		n.Process.AgentPID, n.Process.AgentStart = 101, "S101"
		e.PID, e.ProcStart, e.PanePID = 101, "S101", 100
		h.running[101] = "S101"
	case "wrong server": // the same pane and process on another tmux server
		h.server = "srv2"
	case "codex row":
		e = AgentEntry{Key: "codex:keen", Runtime: tree.RuntimeCodex, Name: "keen", TmuxName: "keen", State: "idle"}
	}
	if c == "unlisted" {
		polled(h)
	} else {
		polled(h, e)
	}
	syncTimes(st, 6)
	return c != "unlisted" && n.LiveKey == e.Key, agentNodeCount(h), n.Status
}

// Which listing binds which record, by word: a Claude record ("" and
// "claude" alike) follows only the listing of its own process (direct,
// adopted, wrapped under the pane's shell, seen on another tmux server, and
// an earlier build's record in its own pane), never a reused
// pid, another pane, another conversation or a hand copy, and it waits while
// its process runs unlisted. A Codex record follows only its own row key and
// is never bound to a Claude listing; with no row it ends.
func TestPinKindBindingByWord(t *testing.T) {
	cases := []string{"direct", "reused pid", "wrong pane", "other conversation", "hand copy", "adopted", "legacy", "legacy unknown", "codex row", "unlisted", "wrapped", "wrong server"}
	claudeFollows := map[string]bool{"direct": true, "adopted": true, "legacy": true, "legacy unknown": true, "wrapped": true, "wrong server": true}
	for _, word := range pinWords {
		for _, c := range cases {
			follows, nodes, status := kindCase(t, word, c)
			wantFollows, wantNodes, wantStatus := claudeFollows[c], 2, tree.StatusIdle
			if word == tree.RuntimeCodex {
				wantFollows, wantStatus = c == "codex row", tree.StatusKilled
				if wantFollows {
					wantStatus = tree.StatusIdle
				}
			}
			if wantFollows || c == "unlisted" {
				wantNodes = 1
			}
			if follows != wantFollows || nodes != wantNodes || status != wantStatus {
				t.Errorf("word %q, %s: follows %v, %d nodes, %v; want %v, %d, %v", word, c, follows, nodes, status, wantFollows, wantNodes, wantStatus)
			}
		}
	}
}

// The same record stays bound to the same process: a Claude record listed by
// its own process keeps its pid and start time over many polls.
func TestPinKindKeepsItsProcess(t *testing.T) {
	for _, word := range []string{"", tree.RuntimeClaude} {
		st, h := newState(t, newFakeProvider("x"))
		h.server = "srv"
		n := ownAgent(t, h, "keen", "term-conv-a", "/p")
		n.AgentRuntime, n.ResumeID = word, "conv-a"
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "keen", ID: "%1", First: tracking.Proc{PID: 100, Start: "S1"}}})
		h.running = map[int]string{100: "S1"}
		polled(h, listedOwn("keen", "conv-a", "S1", "/p"))
		syncTimes(st, 6)
		p := n.Process
		if p.TmuxSession != "keen" || p.TmuxPane != "%1" || p.TmuxPID != 100 || p.AgentPID != 100 || p.AgentStart != "S1" || n.Status != tree.StatusIdle {
			t.Errorf("word %q: record %+v, status %v", word, p, n.Status)
		}
	}
}

// The small decisions each word gets: its row key, whether it is a Claude
// link, whether the sync binds it or follows its row key, whether ps is read
// for it, whether a restart could have stopped it, and how a start in tmux
// names it.
func TestPinKindDecisionsByWord(t *testing.T) {
	for _, word := range pinWords {
		codex := word == tree.RuntimeCodex
		_, h := newState(t, newFakeProvider("x"))
		st := h.self
		n := ownAgent(t, h, "keen", "term-a", "/p")
		n.AgentRuntime, n.ResumeID, n.Process.ClaudeStart = word, "conv-a", "S1"
		wantKey := "claude:term-a"
		if codex {
			n.ClaudeID, wantKey = "keen", "codex:keen"
		}
		if got := agentKey(n); got != wantKey {
			t.Errorf("word %q: key %q, want %q", word, got, wantKey)
		}
		if got := NodeAgentKey(n); got != wantKey {
			t.Errorf("word %q: NodeAgentKey %q, want %q", word, got, wantKey)
		}
		inLinks := false
		for _, x := range st.ClaudeNodes() {
			inLinks = inLinks || x == n
		}
		if inLinks == codex {
			t.Errorf("word %q: in ClaudeNodes %v", word, inLinks)
		}
		h.running = map[int]string{100: "S1"}
		n.LiveKey = agentKey(n)
		r := st.syncRecord("p1", n, time.Now())
		if r.ByKey != codex || r.ProcAlive == codex {
			t.Errorf("word %q: sync record ByKey %v, ProcAlive %v", word, r.ByKey, r.ProcAlive)
		}
		if restartCandidate(n) == codex {
			t.Errorf("word %q: restartCandidate %v", word, !codex)
		}
		// A key made of the tmux name (started, not listed yet).
		saved := n.ClaudeID
		n.ClaudeID, n.LiveKey = "tmux:keen", ""
		wantTmux := "tmux:keen"
		if codex {
			wantTmux = "codex:tmux:keen"
		}
		if got := agentKey(n); got != wantTmux {
			t.Errorf("word %q: tmux-named key %q, want %q", word, got, wantTmux)
		}
		n.ClaudeID = saved
		startedAs(n, "keen-2")
		wantID := "tmux:keen-2"
		if codex {
			wantID = "keen-2"
		}
		if n.ClaudeID != wantID || n.LiveKey != map[bool]string{false: "tmux:keen-2", true: "codex:keen-2"}[codex] {
			t.Errorf("word %q: started as id %q key %q", word, n.ClaudeID, n.LiveKey)
		}
		n.Process.TmuxSession = "keen-2"
		if justStarted(n) == codex {
			t.Errorf("word %q: justStarted %v", word, !codex)
		}
		n.Paused = true
		if startedAndPaused(n) == codex {
			t.Errorf("word %q: startedAndPaused %v", word, !codex)
		}
	}
}

// A stop reaches the very pane and process Arbor recorded, after the check
// again on y, for every word; a paused one is only forgotten.
func TestPinKindStopReachesTheRecordedPane(t *testing.T) {
	for _, word := range pinWords {
		for _, paused := range []bool{false, true} {
			_, h := newState(t, newFakeProvider("x"))
			st := h.self
			n := ownAgent(t, h, "keen", "term-a", "/p")
			n.AgentRuntime, n.ResumeID = word, "conv-a"
			if word == tree.RuntimeCodex {
				n.ClaudeID = "keen"
			}
			tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "keen", ID: "%1", First: tracking.Proc{PID: 100, Start: "S1"}}})
			n.Paused = paused
			h.sources = map[string]SideSource{agentKey(n): {ListedPane: "%1"}}
			h.cursor = n.ID
			st.BeginDeleteAgent()
			if st.agentDel == nil {
				t.Fatalf("word %q paused %v: no question: %q", word, paused, h.notice)
			}
			cmd := st.agentDeleteKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
			if cmd != nil {
				cmd()
			}
			want := []string{"keen %1 100"}
			if paused {
				want = nil
			}
			if !reflect.DeepEqual(h.stopCalls, want) {
				t.Errorf("word %q paused %v: stops %v, want %v (%q)", word, paused, h.stopCalls, want, h.notice)
			}
		}
	}
}

// A record a restart left pointing at a gone process is repaired only for a
// Claude record: a Codex one is never asked about.
func TestPinKindRepairStaleAsksOnlyForClaude(t *testing.T) {
	for _, word := range pinWords {
		_, h := newState(t, newFakeProvider("x"))
		st := h.self
		n := ownAgent(t, h, "keen", "term-a", "/p")
		n.AgentRuntime, n.ResumeID, n.Process.ClaudeStart = word, "conv-a", "S1"
		h.running = map[int]string{}
		st.repairStale()
		asked := len(h.liveAsks) > 0
		if asked == (word == tree.RuntimeCodex) {
			t.Errorf("word %q: asked %v", word, asked)
		}
	}
}

// :restart's reasons by row: a listed Codex agent is "a Codex agent"; a
// record's row (paused or stopped) keeps its own reason.
func TestPinKindRestartReasons(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	run := st.planRestart([]RestartRow{
		{Key: "codex:cx", Name: "cx", Runtime: tree.RuntimeCodex, State: "idle", TmuxName: "cx"},
		{Key: "node:p1:1.1", Name: "sleeper", Runtime: tree.RuntimeClaude, NodeRow: true, State: "paused"},
		{Key: "node:p1:1.2", Name: "stopped", Runtime: tree.RuntimeClaude, NodeRow: true, State: "stopped by a restart"},
	})
	var got []string
	for _, s := range run.Skipped {
		got = append(got, s.Name+": "+s.Why)
	}
	want := []string{"cx: Arbor has no record of this Codex agent in Proj", "sleeper: paused already (w resumes it)", "stopped: stopped by a restart"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("skipped %q, want %q", got, want)
	}
}

// w on an agent in the project folder: a Claude one gets the pause plan, a
// Codex one the refusal it has today.
func TestPinKindPauseInTheProjectFolder(t *testing.T) {
	for _, word := range pinWords {
		_, h := newState(t, newFakeProvider("x"))
		st := h.self
		n := ownAgent(t, h, "keen", "term-a", "/tmp/proj")
		n.AgentRuntime = word
		_, why := st.planPause(n, false)
		if word == tree.RuntimeCodex {
			if why != "Arbor can't yet tell which Codex conversation is this agent's when the folder is shared" {
				t.Errorf("codex: %q", why)
			}
			continue
		}
		if why != "" {
			t.Errorf("word %q: %q", word, why)
		}
	}
}

// R over a record a restart stopped, by word: it is counted and named in R's
// question, and its restore is a Claude Code resume of its conversation
// (restoreItemFor). A Codex record is refused with the table's reason: Arbor
// never starts Claude in place of a Codex agent.
func TestPinKindRestoreAsksForAStoppedRecord(t *testing.T) {
	for _, word := range pinWords {
		_, h := newState(t, newFakeProvider("x"))
		st := h.self
		n := ownAgent(t, h, "keen", "term-a", "/p")
		n.AgentRuntime, n.ResumeID, n.StoppedByRestart = word, "conv-a", true
		st.beginRestoreAll()
		if word == tree.RuntimeCodex {
			const why = "keen: Arbor can't yet tell which Codex conversation is this agent's when the folder is shared"
			if st.RestorePending() || h.notice != "No agent can be restored: "+why {
				t.Errorf("codex: R asked %v: notice %q", st.RestorePending(), h.notice)
			}
			if it, got := st.restoreItemFor(n); got != why || it.Spec.ID != "" {
				t.Errorf("codex: restore %q %+v", got, it)
			}
			continue
		}
		if !st.RestorePending() || !strings.Contains(st.RestorePrompt(), "Restore 1 agent? y/n (keen;") {
			t.Errorf("word %q: R asked %v: %q (notice %q)", word, st.RestorePending(), st.RestorePrompt(), h.notice)
		}
		it, why := st.restoreItemFor(n)
		if why != "" || it.Spec.Runtime != tree.RuntimeClaude {
			t.Errorf("word %q: restore %q runtime %q", word, why, it.Spec.Runtime)
		}
	}
}
