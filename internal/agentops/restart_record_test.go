package agentops

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// These tests are about an agent's record following its process when Arbor
// starts it again (restartall.go, restore.go repairStale). A
// :restart begun in another project once restarted a lead and its
// agents without moving their records, and pause, delete, :restart and :close
// then refused them: "its tmux pane or folder doesn't match what Arbor
// recorded".

// crossProjectRig is the rig's parent agent (in the project folder, recorded
// as session par, pane %3, pid 300) in project px while p1 is open: it is
// planned and restarted in px.
func crossProjectRig(t *testing.T) (*foldRig, RestartRow) {
	t.Helper()
	r := newFoldRigMode(t, rigProjectParent)
	r.h.server = "srv" // a tmux server Arbor saw, so the records it writes name it
	own := folderRestartRow(t, r)
	own.ProjectID = "px"
	r.h.restartRows = []RestartRow{own}
	r.h.rowsIn = map[string][]RestartRow{"px": {own}}
	return r, own
}

func TestRestartInAnotherProjectRecordsTheNewProcess(t *testing.T) {
	r, own := crossProjectRig(t)
	r.beginRestart(t)
	if items := r.st.fold.Restart.Items; len(items) != 1 || !items[0].Own || items[0].NodeID != r.parent.ID {
		t.Fatalf("planned %+v (skipped %+v): the agent Arbor started must be planned as its own", items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "Restarted 1 agent") {
		t.Fatalf("notice %q", r.h.notice)
	}
	if want := []string{"par %3 300"}; !reflect.DeepEqual(r.h.stopCalls, want) || len(r.h.outsideStops) != 0 {
		t.Errorf("stops %v, outside stops %v: it must be stopped as the agent Arbor started", r.h.stopCalls, r.h.outsideStops)
	}
	n := r.h.tree.Get(r.parent.ID)
	if n.Process.TmuxSession != "par" || n.Process.TmuxPane != "%77" || n.Process.TmuxPID != 7777 || n.Process.ClaudeStart != "" || n.Paused || n.Outside {
		t.Fatalf("record after the restart: session %q pane %q pid %d start %q paused %v", n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ClaudeStart, n.Paused)
	}

	// The next poll lists the new process: its start time is recorded.
	polled(r.h, AgentEntry{Key: "claude:term-new", Runtime: tree.RuntimeClaude, ID: "term-new", Name: "parent", State: "idle",
		TmuxName: "par", PID: 7777, ProcStart: "S-new", SessionID: own.SessionID, Cwd: r.repo, Pane: "%77"})
	r.st.SyncClaudeNodes(time.Now())
	if n.Process.ClaudeStart != "S-new" || n.Process.TmuxPane != "%77" || n.ClaudeID != "term-new" {
		t.Fatalf("after the poll: start %q pane %q id %q", n.Process.ClaudeStart, n.Process.TmuxPane, n.ClaudeID)
	}

	// A later pause (p) and :restart take it as the agent Arbor recorded.
	now := own
	now.Key, now.ListID, now.Pane, now.PID, now.ProcStart = "claude:term-new", "term-new", "%77", 7777, "S-new"
	r.h.rowsIn["px"], r.h.restartRows = []RestartRow{now}, []RestartRow{now}
	if _, why := r.st.restartItemFor(now); why != "" {
		t.Fatalf("refused after the restart: %s", why)
	}
	r.h.stopCalls = nil
	drain(t, r.st, r.st.StopLikeRestart(now.Key))
	if want := []string{"par %77 7777"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("pause stops %v, want %v (notice %q)", r.h.stopCalls, want, r.h.notice)
	}
}

// staleOwn is an agent Arbor started whose record (pane %1, pid 100, start
// S1) is from before a restart that did not record its new process.
func staleOwn(t *testing.T, h *fakeHost) *tree.Node {
	t.Helper()
	n := ownAgent(t, h, "keen", "term-conv", t.TempDir())
	n.ResumeID, n.Process.ClaudeStart = "conv", "S1"
	h.running = map[int]string{} // pid 100 is gone
	return n
}

func liveEntry(n *tree.Node) AgentEntry {
	return AgentEntry{Key: "claude:term-conv", Runtime: tree.RuntimeClaude, ID: "term-conv", Name: "keen", State: "idle",
		TmuxName: "keen", PID: 900, ProcStart: "S9", SessionID: "conv", Cwd: n.ClaudeCwd, Pane: "%9"}
}

func TestAStaleRecordIsAdoptedByTheOneLiveProcessOfItsAgent(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := staleOwn(t, h)
	h.live = map[string]LiveProcess{n.ID: {Session: "keen", Pane: "%9", PID: 900, Start: "S9"}}
	polled(h, liveEntry(n))
	before := h.saves
	st.SyncClaudeNodes(time.Now())
	if n.Process.TmuxSession != "keen" || n.Process.TmuxPane != "%9" || n.Process.TmuxPID != 900 || n.Process.ClaudeStart != "S9" || n.StoppedByRestart {
		t.Fatalf("record: session %q pane %q pid %d start %q stopped %v", n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ClaudeStart, n.StoppedByRestart)
	}
	// The identity the tracking rule binds by is the live process's, written
	// the one way (tracking.WriteProcess), not the dead one's.
	if n.Process.AgentPID != 900 || n.Process.AgentStart != "S9" || n.Process.PaneStart != "S9" || n.Process.ProcAt == 0 || n.Process.ProcServer != h.server {
		t.Errorf("identity after the repair: agent %d %q pane start %q at %d server %q", n.Process.AgentPID, n.Process.AgentStart, n.Process.PaneStart, n.Process.ProcAt, n.Process.ProcServer)
	}
	if h.saves == before {
		t.Error("the repaired record was not saved")
	}
	if !strings.Contains(strings.Join(h.events, "\n"), "its record follows the process it runs as now") {
		t.Errorf("no log line: %v", h.events)
	}
	if got := h.TrackedNode(liveEntry(n).ID); got != n {
		t.Error("the live process is not matched to the node after the repair")
	}
}

func TestAStaleRecordAdoptsNothingWithoutAProvableProcess(t *testing.T) {
	for name, change := range map[string]func(h *fakeHost, n *tree.Node){
		"no candidate (or an ambiguous one)": func(h *fakeHost, n *tree.Node) { delete(h.live, n.ID) },
		"the recorded process still runs":    func(h *fakeHost, n *tree.Node) { h.running[100] = "S1" },
		"the poll did not read it":           func(h *fakeHost, n *tree.Node) { h.asked = map[int]bool{} },
		"paused":                             func(h *fakeHost, n *tree.Node) { n.Paused = true },
		"stopped by a restart":               func(h *fakeHost, n *tree.Node) { n.StoppedByRestart = true },
		"adopted, not started by Arbor":      func(h *fakeHost, n *tree.Node) { n.Outside = true },
		"another node records that process": func(h *fakeHost, n *tree.Node) {
			o := ownAgent(h.t, h, "other", "term-other", n.ClaudeCwd)
			o.Process.TmuxPID = 900
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			n := staleOwn(t, h)
			h.live = map[string]LiveProcess{n.ID: {Session: "keen", Pane: "%9", PID: 900, Start: "S9"}}
			change(h, n)
			polled(h)
			st.SyncClaudeNodes(time.Now())
			if n.Process.TmuxPane != "%1" || n.Process.TmuxPID != 100 {
				t.Errorf("record moved to pane %q pid %d", n.Process.TmuxPane, n.Process.TmuxPID)
			}
		})
	}
}

// The refusal itself stays: a row whose pane is not the recorded one is
// refused (the repair only moves a record whose process is provably gone).
func TestARealMismatchIsStillRefused(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	row := folderRestartRow(t, r)
	// The recorded process (pid and start) listed in another pane: the rule
	// still binds it to its record (a process is its pid and start), and the
	// pane check refuses it. A row of another process finds no record at all.
	row.Pane = "%9"
	r.h.restartRows = []RestartRow{row} // listed, so the rule sees it
	if _, why := r.st.restartItemFor(row); !strings.Contains(why, "can't confirm which running agent this is") {
		t.Errorf("why = %q", why)
	}
	// Another process in that pane (its pid changed): refused too, as no
	// record of Arbor's (the rule binds it to none).
	other := row
	other.Pane, other.PID, other.ProcStart = "%3", 900, "S900"
	r.h.restartRows = []RestartRow{other}
	// The agent's own process still runs: 900 is not it started again in its
	// pane (rule row 5b binds a new claude there only once the recorded one is
	// gone).
	r.h.running = map[int]string{300: "S300"}
	if it, why := r.st.restartItemFor(other); why == "" || it.Own {
		t.Errorf("a changed pid was planned: %+v", it)
	} else if !strings.Contains(why, "no record of it") {
		t.Errorf("why = %q", why)
	}
}

// Regression: busy-shell :restart: the agent came back under another name
// (the shell left in its pane was busy) and the bottom line only said
// "Restarted 1 agent". It says where it runs now and why, as :close does.
func TestRestartSaysWhenTheAgentCameBackUnderAnotherName(t *testing.T) {
	r, _ := crossProjectRig(t)
	r.h.startNotes = map[string]string{"par": "the shell left in its pane is busy"}
	r.beginRestart(t)
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "Restarted 1 agent, ") || !strings.Contains(r.h.notice, " as par (the shell left in its pane is busy)") {
		t.Fatalf("notice %q", r.h.notice)
	}
}

// :restart passes the agent's own node's skip (found in review).
func TestRestartPassesTheAgentsOwnSkip(t *testing.T) {
	for _, skip := range []bool{true, false} {
		r, _ := crossProjectRig(t)
		r.parent.SkipPermissions = skip
		r.beginRestart(t)
		r.press(t, "y")
		if len(r.h.resumes) != 1 || r.h.resumes[0].Skip != skip {
			t.Fatalf("skip %v: resumes = %+v", skip, r.h.resumes)
		}
	}
}

// Right after a :restart the list still shows the replaced process, idle as
// it was before the stop, while the new one may already work (found in review). :restart (and :close and p, which use the same checks) refuse it
// until a poll reads the new process's state.
func TestARestartRightAfterARestartWaitsForThePoll(t *testing.T) {
	r, own := crossProjectRig(t)
	r.beginRestart(t)
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "Restarted 1 agent") {
		t.Fatalf("notice %q", r.h.notice)
	}
	run := r.st.planRestart([]RestartRow{own}) // the old listing, still "idle"
	if len(run.Items) != 0 || len(run.Skipped) != 1 || run.Skipped[0].Why != "just restarted, try again in a moment" {
		t.Fatalf("a second :restart before the poll: items %+v skipped %+v", run.Items, run.Skipped)
	}
	if why := r.st.RestartRefusal(own.Key); why != "just restarted, try again in a moment" {
		t.Errorf("the refusal :close and p give: %q", why)
	}
}
