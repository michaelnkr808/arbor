package agentops

import (
	"errors"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Review: a claude --resume of an agent's conversation in
// another terminal (a hand copy) can hold the conversation's plain id, the
// key of Arbor's record of the agent. An outside entry used to take that
// record over and end it. These tests give the ids the way a poll does
// (agentsview.GiveIDs), so the keys collide as they do for real.

// idsOf gives the sessions ids as a poll does, and returns them by pid.
func idsOf(started map[int]bool, ss ...claudecode.Session) map[int]string {
	agentsview.GiveIDs(ss, started)
	out := map[int]string{}
	for _, s := range ss {
		out[s.PID] = s.ID
	}
	return out
}

// handEntry is the hand copy's listing (an agent Arbor did not start).
func handEntry(id string, pid int, dir string) AgentEntry {
	return AgentEntry{Key: "claude:" + id, Runtime: tree.RuntimeClaude, ID: id, Name: "parent", State: "idle",
		Outside: true, PID: pid, ProcStart: "S-hand", SessionID: "sess-P1", Cwd: dir, TmuxName: "plain", TmuxSession: "plain", Pane: "%9", PanePID: pid}
}

// The agent is paused while the hand copy runs: the next poll lists only the
// hand copy, which now has the plain id, the key of the paused record. The
// record stays paused and resumable.
func TestAHandCopyAloneNeverEndsThePausedAgent(t *testing.T) {
	r, p := folderRig(t)
	ids := idsOf(map[int]bool{300: true},
		claudecode.Session{SessionID: "sess-P1", PID: 300}, claudecode.Session{SessionID: "sess-P1", PID: 9})
	p.ClaudeID, p.LiveKey = ids[300], ""
	own := AgentEntry{Key: "claude:" + ids[300], Runtime: tree.RuntimeClaude, ID: ids[300], Name: "parent", State: "idle", TmuxName: "par",
		PID: 300, Pane: "%3", SessionID: "sess-P1", Cwd: r.repo, StartedHere: true, StartedPane: "%3", StartedPID: 300}
	polled(r.h, own, handEntry(ids[9], 9, r.repo))
	syncTimes(r.st, 2)
	r.h.sources = map[string]SideSource{"claude:" + ids[300]: {Fork: "sess-P1", Folder: r.repo, ListedPane: "%3"}}
	r.h.cursor = p.ID
	drain(t, r.st, r.st.PauseOrResume())
	r.press(t, "y")
	if !p.Paused {
		t.Fatalf("not paused: %q", r.h.notice)
	}
	key := agentKey(p)

	alone := idsOf(nil, claudecode.Session{SessionID: "sess-P1", PID: 9})
	if "claude:"+alone[9] != key {
		t.Fatalf("the hand copy alone has id %q, the paused record key %q: the keys must collide for this test", alone[9], key)
	}
	polled(r.h, handEntry(alone[9], 9, r.repo))
	syncTimes(r.st, 4)
	if n := r.h.tree.Get(p.ID); n == nil || !n.Paused || n.Status == tree.StatusKilled || n.ClaudeID == "" || n.ResumeID != "sess-P1" || n.Outside {
		t.Fatalf("the paused agent's record was taken by the hand copy: %+v", n)
	}
	r.h.cursor = p.ID
	r.h.resumes = nil
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 1 || r.h.resumes[0].ID != "sess-P1" {
		t.Errorf("w did not resume the paused agent: %v, notice %q", r.h.resumes, r.h.notice)
	}
}

// A hand copy that started before the agent's :restart has the lower pid, so
// a window with no start record of the restarted process (another window)
// gives it the plain id, the key the agent's record holds. In either order of
// the poll's entries, the agent keeps its record and the hand copy its own.
func TestAHandCopyOlderThanTheRestartedAgentNeverEndsIt(t *testing.T) {
	for _, handFirst := range []bool{true, false} {
		r, p := folderRig(t)
		// Before: the agent (pid 300) and the hand copy (pid 500).
		before := idsOf(nil, claudecode.Session{SessionID: "sess-P1", PID: 300}, claudecode.Session{SessionID: "sess-P1", PID: 500})
		p.ClaudeID, p.LiveKey = before[300], ""
		own := AgentEntry{Key: "claude:" + before[300], Runtime: tree.RuntimeClaude, ID: before[300], Name: "parent", State: "idle", TmuxName: "par",
			PID: 300, Pane: "%3", SessionID: "sess-P1", Cwd: r.repo}
		polled(r.h, own, handEntry(before[500], 500, r.repo))
		syncTimes(r.st, 2)
		// The agent was restarted: its record names the new process (pid 7777,
		// pane %77) while it still holds the plain key.
		p.Process.TmuxPane, p.Process.TmuxPID, p.Process.ClaudeStart = "%77", 7777, ""
		after := idsOf(nil, claudecode.Session{SessionID: "sess-P1", PID: 7777}, claudecode.Session{SessionID: "sess-P1", PID: 500})
		if after[500] != before[300] {
			t.Fatalf("the hand copy has id %q, the record key %q: the keys must collide for this test", after[500], before[300])
		}
		restarted := AgentEntry{Key: "claude:" + after[7777], Runtime: tree.RuntimeClaude, ID: after[7777], Name: "parent", State: "idle", TmuxName: "par",
			PID: 7777, Pane: "%77", SessionID: "sess-P1", Cwd: r.repo}
		entries := []AgentEntry{restarted, handEntry(after[500], 500, r.repo)}
		if handFirst {
			entries = []AgentEntry{entries[1], entries[0]}
		}
		polled(r.h, entries...)
		syncTimes(r.st, 4)
		n := r.h.tree.Get(p.ID)
		if n == nil || n.Status == tree.StatusKilled || n.Outside || n.ClaudeID != after[7777] || n.ClaudeCwd != r.repo {
			t.Fatalf("hand first %v: the agent's record was ended or taken: %+v", handFirst, n)
		}
		var hand *tree.Node
		for _, o := range r.h.tree.State().Nodes {
			if o.Outside && o.Process.ClaudePID == 500 && o.Status != tree.StatusKilled {
				hand = o
			}
		}
		if hand == nil || hand.ID == p.ID {
			t.Errorf("hand first %v: the hand copy has no node of its own", handFirst)
		}
		r.h.cursor = p.ID
		r.h.sources = map[string]SideSource{"claude:" + after[7777]: {Fork: "sess-P1", Folder: r.repo, ListedPane: "%77"}}
		drain(t, r.st, r.st.PauseOrResume())
		if !r.st.AgentFoldOpen() {
			t.Errorf("hand first %v: the agent can't be paused: %q", handFirst, r.h.notice)
		}
	}
	// With this window's start record of the restarted process, that process
	// keeps the plain id anyway.
	if ids := idsOf(map[int]bool{7777: true}, claudecode.Session{SessionID: "sess-P1", PID: 7777}, claudecode.Session{SessionID: "sess-P1", PID: 500}); ids[7777] != "term-sess-P1" {
		t.Errorf("the restarted agent's process got %q", ids[7777])
	}
}

// Review: Arbor's agent dies (not paused) while a hand copy of
// its conversation keeps running. The hand copy, now alone, gets the plain
// id, the key of the dead agent's record. The record must not take the hand
// copy for its agent (its state, "still listed"): it goes through the misses
// and ends, and the hand copy has a node of its own. The hand copy is listed
// either as an agent Arbor did not start (in a tmux session of its own) or
// as a plain terminal session (no tmux), or in another pane of the agent's
// own tmux session (the three cases of this test: "own session",
// "plain terminal" and "agent's session").
func TestAHandCopyNeverKeepsADeadAgentRunning(t *testing.T) {
	for _, where := range []string{"own session", "plain terminal", "agent's session"} {
		r, p := folderRig(t)
		ids := idsOf(map[int]bool{300: true},
			claudecode.Session{SessionID: "sess-P1", PID: 300}, claudecode.Session{SessionID: "sess-P1", PID: 500})
		p.ClaudeID, p.LiveKey, p.ResumeID = ids[300], "", "sess-P1"
		own := AgentEntry{Key: "claude:" + ids[300], Runtime: tree.RuntimeClaude, ID: ids[300], Name: "parent", State: "idle", TmuxName: "par",
			PID: 300, Pane: "%3", SessionID: "sess-P1", Cwd: r.repo, StartedHere: true, StartedPane: "%3", StartedPID: 300}
		hand := func(id, state string) AgentEntry {
			e := handEntry(id, 500, r.repo)
			e.State = state
			switch where {
			case "plain terminal":
				e.Outside, e.TmuxName, e.TmuxSession, e.Pane, e.PanePID = false, "", "", "", 0
			case "agent's session": // another window or pane of the agent's own tmux session: Arbor's name, so not outside
				e.Outside, e.TmuxName, e.TmuxSession = false, "par", "par"
			}
			return e
		}
		polled(r.h, own, hand(ids[500], "idle"))
		syncTimes(r.st, 2)

		// Arbor's process ends; the hand copy runs on, alone, now with the plain id.
		alone := idsOf(map[int]bool{300: true}, claudecode.Session{SessionID: "sess-P1", PID: 500})
		if alone[500] != ids[300] {
			t.Fatalf("the hand copy alone has %q, the record %q: the keys must collide for this test", alone[500], ids[300])
		}
		r.h.running = map[int]string{} // pid 300 is gone
		r.h.sessions = []claudecode.Session{{ID: alone[500], SessionID: "sess-P1", PID: 500, State: claudecode.StateWorking, Cwd: r.repo}}
		polled(r.h, hand(alone[500], "working"))
		syncTimes(r.st, 6)
		n := r.h.tree.Get(p.ID)
		if n != nil && n.Status != tree.StatusKilled && !n.StoppedByRestart {
			t.Errorf("%s: the dead agent's record still runs with the hand copy's state %q: %+v", where, n.ClaudeState, n)
		}
		if got := r.st.ClaudeNodeFor(alone[500]); got != nil && got.ID == p.ID {
			t.Errorf("%s: the hand copy's id finds the dead agent's record", where)
		}
		var mine *tree.Node
		for _, o := range r.h.tree.State().Nodes {
			if o.ID != p.ID && o.ClaudeID == alone[500] && o.Status != tree.StatusKilled {
				mine = o
			}
		}
		if mine == nil {
			t.Errorf("%s: the hand copy has no node of its own", where)
		}
	}
}

// Regression: with a hand copy of an agent's conversation running,
// :restart stopped the agent and then could not start it again ("that
// conversation is running right now"), leaving it paused, with the reason cut
// inside nested brackets. :restart now sees the other copy before it stops
// anything, and leaves the agent running with one plain reason.
func TestRestartLeavesAnAgentAloneWhileAHandCopyOfItsConversationRuns(t *testing.T) {
	r, p := folderRig(t)
	gone := map[int]bool{}
	listedProcessGone = func(pid int) bool { return gone[pid] }
	t.Cleanup(func() {
		listedProcessGone = func(pid int) bool { return pid > 1 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	})
	row := folderRestartRow(t, r)
	ids := idsOf(map[int]bool{300: true},
		claudecode.Session{SessionID: row.SessionID, PID: 300}, claudecode.Session{SessionID: row.SessionID, PID: 500})
	row.ListID, row.Key = ids[300], "claude:"+ids[300]
	p.ClaudeID = ids[300]
	r.h.restartRows = []RestartRow{row}
	r.h.sessions = []claudecode.Session{
		{ID: ids[300], SessionID: row.SessionID, PID: 300},
		{ID: ids[500], SessionID: row.SessionID, PID: 500}, // the hand copy
	}
	r.h.polled = true
	drain(t, r.st, r.st.BeginRestartAll())
	if r.st.AgentFoldOpen() || len(r.h.stopCalls) != 0 || p.Paused {
		t.Fatalf("the agent was taken for a restart while a hand copy runs: pane %v, stops %v, paused %v", r.st.AgentFoldOpen(), r.h.stopCalls, p.Paused)
	}
	want := "another copy of its conversation runs in process 500, so it could not be started again"
	if !strings.Contains(r.h.notice, want) || strings.Count(r.h.notice, "(") > 1 {
		t.Errorf("notice %q, want one plain reason: %q", r.h.notice, want)
	}
	// The same through :close's and the inbox's stop.
	drain(t, r.st, r.st.StopLikeRestart(row.Key))
	if len(r.h.stopCalls) != 0 || !strings.Contains(r.h.notice, want) {
		t.Errorf("the stop :close makes: stops %v, notice %q", r.h.stopCalls, r.h.notice)
	}
	// Once the hand copy has ended (its listing is from before), it restarts.
	gone[500] = true
	r.beginRestart(t)
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "Restarted 1 agent") {
		t.Errorf("after the hand copy ended: %q", r.h.notice)
	}
}

// Review: the agent's own listing can name another tmux
// session while it is the very process its record holds (its pane shown
// beside another Arbor window in the same tmux session, or the session moved
// or renamed). It stays on its record: one node, the record never ended.
func TestTheRecordedProcessListedElsewhereKeepsItsRecord(t *testing.T) {
	r, p := folderRig(t)
	ids := idsOf(map[int]bool{300: true}, claudecode.Session{SessionID: "sess-P1", PID: 300})
	p.ClaudeID, p.LiveKey, p.ResumeID = ids[300], "", "sess-P1"
	// The record Arbor wrote for its process (with the start it read).
	tracking.WriteProcess(p, tracking.Written{Pane: tracking.Pane{Server: r.h.server, Session: "par", ID: "%3", First: tracking.Proc{PID: 300, Start: "S300"}}, At: time.Now()})
	own := AgentEntry{Key: "claude:" + ids[300], Runtime: tree.RuntimeClaude, ID: ids[300], Name: "parent", State: "idle", TmuxName: "par",
		PID: 300, ProcStart: "S300", Pane: "%3", SessionID: "sess-P1", Cwd: r.repo, StartedHere: true, StartedPane: "%3", StartedPID: 300}
	polled(r.h, own)
	syncTimes(r.st, 2)
	r.h.running = map[int]string{300: "S300"} // it runs on
	shown := own
	shown.TmuxName = "arbor" // its pane sits in Arbor's session now
	polled(r.h, shown)
	syncTimes(r.st, 6)
	n := r.h.tree.Get(p.ID)
	if n == nil || n.Status == tree.StatusKilled || n.StoppedByRestart || n.ClaudeID != ids[300] {
		t.Fatalf("the record of the running agent was ended or taken: %+v", n)
	}
	count := 0
	for _, o := range r.h.tree.State().Nodes {
		if o.Type == tree.NodeAgent && o.ResumeID == "sess-P1" && o.Status != tree.StatusKilled || o.ClaudeID == ids[300] && o.Status != tree.StatusKilled {
			count++
		}
	}
	if count != 1 {
		t.Errorf("%d live nodes for the one agent, want 1", count)
	}
	if got := r.st.ClaudeNodeFor(ids[300]); got == nil || got.ID != p.ID {
		t.Errorf("its listing does not find its record: %v", got)
	}
}

// Regression: an agent :restart leaves running because
// another copy of its conversation is open counts as not restarted on the
// last line, and is named with the reason.
func TestRestartSaysWhichAgentItLeftRunningForAnotherCopy(t *testing.T) {
	r := newFoldRig(t, true)
	gone := map[int]bool{}
	listedProcessGone = func(pid int) bool { return gone[pid] }
	t.Cleanup(func() {
		listedProcessGone = func(pid int) bool { return pid > 1 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	})
	own := ownRestartRow(r) // restarts
	held := restartRow("fa", 101)
	held.Outside, held.Name = true, "fa"
	r.h.launches = map[int]RestartLaunch{101: {Model: "haiku"}}
	r.h.restartRows = []RestartRow{own, held}
	r.h.sessions = []claudecode.Session{{ID: "fa", SessionID: held.SessionID, PID: 101}, {ID: "fa-hand", SessionID: held.SessionID, PID: 555}}
	r.beginRestart(t)
	if q := "Restart 1 idle agent? y/n (each keeps its conversation; fa stays running: another copy of its conversation is open; own)"; r.h.notice != q {
		t.Errorf("question %q\nwant     %q", r.h.notice, q)
	}
	r.press(t, "y")
	want := "Restarted 1 agent, continuing its own conversation; fa left running: another copy of its conversation is open"
	if r.h.notice != want {
		t.Errorf("notice %q\nwant   %q", r.h.notice, want)
	}
	two := &restartRun{LeftRunning: []string{"fa", "fb"}}
	if got := two.leftRunningWords("left", "left"); got != "fa, fb left running: other copies of their conversations are open" {
		t.Errorf("two left running: %q", got)
	}
}

// A hand copy in another pane of the
// agent's own tmux session. The Agents view gives it no start record (the
// start journal names its pane and process only: tracking.OriginOf row 3;
// agentsview TestAHandCopyInTheAgentsSessionHasNoStartRecord). Over several
// polls it keeps one node, which never records the agent's pane and pid.
func TestAHandCopyInTheAgentsSessionNeverTakesTheStartRecord(t *testing.T) {
	r, p := folderRig(t)
	ids := idsOf(map[int]bool{300: true},
		claudecode.Session{SessionID: "sess-P1", PID: 300}, claudecode.Session{SessionID: "sess-P1", PID: 500})
	p.ClaudeID, p.LiveKey, p.ResumeID = ids[300], "", "sess-P1"
	r.h.running = map[int]string{300: "", 500: ""}
	own := AgentEntry{Key: "claude:" + ids[300], Runtime: tree.RuntimeClaude, ID: ids[300], Name: "parent", State: "idle", TmuxName: "par",
		PID: 300, Pane: "%3", SessionID: "sess-P1", Cwd: r.repo, StartedHere: true, StartedPane: "%3", StartedPID: 300}
	hand := AgentEntry{Key: "claude:" + ids[500], Runtime: tree.RuntimeClaude, ID: ids[500], Name: "parent", State: "working", TmuxName: "par",
		PID: 500, Pane: "%9", SessionID: "sess-P1", Cwd: r.repo}
	polled(r.h, own, hand)
	syncTimes(r.st, 7)
	var mine []*tree.Node
	for _, n := range r.h.tree.State().Nodes {
		if n.Type != tree.NodeAgent || n.ID == p.ID || n.ID == r.child.ID {
			continue
		}
		mine = append(mine, n)
		if n.Process.TmuxPane == "%3" || n.Process.TmuxPID == 300 {
			t.Errorf("the hand copy's node records the agent's pane or pid: %+v", n)
		}
	}
	if len(mine) != 1 || mine[0].ClaudeID != ids[500] {
		t.Errorf("%d nodes for the hand copy, want one: %v", len(mine), ids2(mine))
	}
	if p.Status == tree.StatusKilled || p.ClaudeID != ids[300] {
		t.Errorf("the agent's record: %+v", p)
	}
}

// Review: right after a start (or with the card missing) no
// start time is known. A process of another conversation that got the
// recorded pid, in another tmux session, never takes the dead record: it would
// hold the stranger's conversation, and a later w or R would continue that
// conversation under the agent's name.
func TestAReusedPidOfAnotherConversationNeverTakesADeadRecord(t *testing.T) {
	for _, pane := range []string{"%3", "%9"} {
		r, p := folderRig(t)
		p.ResumeID, p.Process.ClaudeStart = "sess-P1", "" // just started: no start time yet
		startedAs(p, "par")
		r.h.running = map[int]string{300: ""} // pid 300 runs: the stranger's now
		stranger := AgentEntry{Key: "claude:term-stranger", Runtime: tree.RuntimeClaude, ID: "term-stranger", Name: "x", State: "working",
			TmuxName: "s", Pane: pane, PID: 300, SessionID: "stranger", Cwd: r.repo}
		polled(r.h, stranger)
		syncTimes(r.st, 2)
		if p.ResumeID != "sess-P1" || p.ClaudeID == "term-stranger" {
			t.Errorf("pane %s: the record took the stranger's conversation: %+v", pane, p)
		}
		if got := r.st.ClaudeNodeFor("term-stranger"); got != nil && got.ID == p.ID {
			t.Errorf("pane %s: the stranger's id finds the agent's record", pane)
		}
	}
}

// Review: the very process (its recorded pid and start time)
// listed under another tmux session (a renamed session, a pane joined into
// another window, a poll where ShownOrigins failed) goes on to a new
// conversation with /clear. It stays on its record, which follows the new
// conversation: the conversation check is only for a process no start time
// proves.
func TestTheRecordedProcessElsewhereKeepsItsRecordThroughAClear(t *testing.T) {
	r, p := folderRig(t)
	p.ClaudeID, p.LiveKey, p.ResumeID, p.Process.ClaudeStart = "P1", "", "sess-P1", "S1"
	r.h.running = map[int]string{300: "S1"}
	listed := func(id, conv string) AgentEntry {
		return AgentEntry{Key: "claude:" + id, Runtime: tree.RuntimeClaude, ID: id, Name: "parent", State: "idle",
			TmuxName: "other", Pane: "%3", PID: 300, ProcStart: "S1", SessionID: conv, Cwd: r.repo}
	}
	polled(r.h, listed("P1", "sess-P1"))
	syncTimes(r.st, 2)
	polled(r.h, listed("P2", "sess-P2")) // /clear: a new conversation, the same process
	syncTimes(r.st, 6)
	if p.Status == tree.StatusKilled || p.StoppedByRestart || p.ResumeID != "sess-P2" || p.ClaudeID != "P2" || p.Process.TmuxPID != 300 {
		t.Fatalf("the record did not follow its own process through /clear: %+v", p)
	}
	for _, n := range r.h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ID != p.ID && n.ID != r.child.ID && n.Status != tree.StatusKilled {
			t.Errorf("a second node for the agent: %+v", n)
		}
	}
}

// Review: in the gap after :restart, w or R, a hand copy of
// the conversation in another pane of the agent's tmux session is not the
// agent: the Agents view gives it no start record (the journal names a pane
// and its process), and its row never resolves to the agent's record.
func TestAHandCopyInTheAgentsSessionIsNotTheAgentStartedAgain(t *testing.T) {
	r, p := folderRig(t)
	gone := map[int]bool{}
	listedProcessGone = func(pid int) bool { return gone[pid] }
	t.Cleanup(func() {
		listedProcessGone = func(pid int) bool { return pid > 1 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	})
	p.ResumeID = "sess-P1"
	startedAs(p, "par") // just started again: par, %3, pid 300
	hand := AgentEntry{Key: "claude:hand", Runtime: tree.RuntimeClaude, ID: "hand", Name: "parent", State: "working", TmuxName: "par",
		Pane: "%9", PID: 500, SessionID: "sess-P1", Cwd: r.repo}
	polled(r.h, hand)
	if got := r.st.StartedAgainNode("claude:hand"); got != "" {
		t.Errorf("the hand copy's row finds the agent's record %q", got)
	}
}
