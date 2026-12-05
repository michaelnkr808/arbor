package agentops

import (
	"fmt"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Review: one table over a listed Claude session against
// Arbor's record of an agent (tmux session par, pane %3, pid 300), so no edge
// of "which process is this listing" is found one at a time again. The
// listing has the record's pid or another, its tmux session or another, its
// pane or another; the record's process is alive or dead; the record is
// running, paused, stopped by a restart, or just started again (known by its
// tmux name until listed). With the record's pid, the listing is the very
// process (same start time), the pid reused by another (another start time),
// no start time is known, or only one side knows it (review rounds 7 and 8). Ids come from agentsview.GiveIDs and every poll
// goes through SyncClaudeNodes. The flags the Agents view would set on the
// entries (started here, outside) follow its rules: Arbor's start record of
// session par (pane %3, pid 300) stands for a listing only by the journal
// rule of the origin table (tracking.OriginOf: its pane, the very process);
// a session in another tmux session is outside unless it is the recorded
// process, or a second live process of the conversation is listed.
//
// For each case: the listing lands on the record exactly when the one
// tracking rule binds it there (internal/tracking Binds: since the poll's
// sync follows the rule, a record of an earlier build binds only in
// its own session, and no start time on either side is Unknown, which neither
// binds nor misses); at most one node besides the record stands for the
// listing and nodes never pile up; no node of another process ever records
// the agent's pane and pid; and the record is never split off the process it
// is bound to nor kept running by another process. (A record paused or
// stopped by a restart stays so: a listing of its very process, which such a
// record has no live claim on, may get a node of its own.)
func TestAListingAgainstARecordEveryCase(t *testing.T) {
	const conv = "sess-P1"
	for _, state := range []string{"running", "paused", "stopped", "just started"} {
		for _, alive := range []bool{true, false} {
			for _, pid := range []int{300, 500} {
				starts := []string{"other"} // another process: its own start time
				if pid == 300 {
					// The recorded pid: the very process (same start time), the pid
					// reused by another process (another start time), or no start
					// time known on either side.
					starts = []string{"same", "reused", "unknown", "record only", "listing only"}
				}
				for _, start := range starts {
					for _, session := range []string{"par", "other"} {
						for _, pane := range []string{"%3", "%9"} {
							if !matrixPossible(state, alive, pid, start, session, pane) {
								continue
							}
							name := fmt.Sprintf("%s/alive=%v/pid=%d/start=%s/session=%s/pane=%s", state, alive, pid, start, session, pane)
							t.Run(name, func(t *testing.T) {
								matrixCase(t, conv, state, alive, pid, start, session, pane)
							})
						}
					}
				}
			}
		}
	}
}

// matrixSame is whether the listing is the recorded process, by the rules
// the test pins: the recorded pid with the recorded start time is; a reused
// pid is not; otherwise its own pane is (a wrapped agent under another pid in
// its session, or its pane shown in another session), and another pane is not.
func matrixSame(pid int, start, session, pane string) bool {
	switch {
	case pid == 300 && start == "same":
		return true
	case pid == 300 && start == "reused":
		return false
	}
	return pane == "%3" && (session == "par" || pid == 300)
}

// matrixExpect is what docs/reference/agent-tracking.md says the listing is to
// the record, for these records (an earlier build's: pane %3 of session par,
// pid 300, its start time "S-rec" or none, no tmux server id). bound is "Is
// this listing that record's process?" answering Yes; undecided is Unknown.
//
//   - paused or stopped by a restart: no live claim (row 1).
//   - another pid: only a claude started again in its own pane binds (5b), and
//     these records name no tmux server, so none does.
//   - its pid with its start time known (row 3): the same start binds; the
//     listing's card missing, ps reads the start: the recorded process while
//     it runs, another process's once the pid was reused.
//   - no start time on the record (row 6a): its pid, pane and session only;
//     with no start on either side it is Unknown (row 7).
//
// The matrix's own physics (matrixSame) say the listing is the agent in more
// cases: a record of an earlier build shown in another session, and a wrapped
// claude under another pid; the design gives those up on purpose.
//
// sure is false where the answer depends on what the record learned first: a
// running record with no start time is listed on its own before the probe,
// and when ps reads its start then, the record learns it (rows 6a and 3) and
// from then on row 3 decides by that start, which the stand-in's ps makes up.
func matrixExpect(state string, alive bool, pid int, start, session, pane string) (bound, undecided, sure bool) {
	switch {
	case state == "paused" || state == "stopped":
		return false, false, true
	case pid != 300:
		return false, false, true
	}
	switch start {
	case "same":
		return true, false, true
	case "reused":
		return false, false, true
	case "record only":
		return alive, false, true
	}
	if state == "running" && !alive {
		return false, false, false
	}
	if pane != "%3" || session != "par" {
		return false, false, true
	}
	if start == "unknown" && alive {
		return false, true, true
	}
	return true, false, true
}

// matrixPossible leaves out what can't be: the recorded process alive while
// another process lists under its pid, and a record just started again that
// knows its start time (starting again clears it until a poll reads it).
func matrixPossible(state string, alive bool, pid int, start, session, pane string) bool {
	return !(alive && pid == 300 && !matrixSame(pid, start, session, pane)) && !(state == "just started" && start == "record only")
}

func matrixCase(t *testing.T, conv, state string, alive bool, pid int, start, session, pane string) {
	r, p := folderRig(t)
	sameProc := matrixSame(pid, start, session, pane)
	recStart, probeStart := "S-rec", "S-other"
	switch start {
	case "same":
		probeStart = "S-rec"
	case "reused":
		probeStart = "S-new"
	case "unknown":
		recStart, probeStart = "", ""
	case "record only": // the listing's card is missing
		probeStart = ""
	case "listing only": // the record has not read its start time yet
		recStart, probeStart = "", "S-rec"
	}
	// The agent's own listing, beside the probe: a running agent's is listed;
	// one just started again is not listed yet (the gap after :restart, w or R).
	ownListed := alive && state == "running" && !sameProc

	plain := idsOf(map[int]bool{300: true}, claudecode.Session{SessionID: conv, PID: 300})[300]
	p.ClaudeID, p.LiveKey, p.ResumeID = plain, "", conv
	switch state {
	case "paused":
		p.Paused, p.ClaudeState = true, "paused"
	case "stopped":
		p.StoppedByRestart = true
	case "just started":
		startedAs(p, "par")
	}
	p.Process.ClaudeStart = recStart
	r.h.running = map[int]string{}
	switch {
	case alive:
		r.h.running[300] = recStart
	case pid == 300 && start == "reused":
		r.h.running[300] = probeStart // the pid now belongs to another process
	}
	ownEntry := func(id string) AgentEntry {
		return AgentEntry{Key: "claude:" + id, Runtime: tree.RuntimeClaude, ID: id, Name: "parent", State: "idle", TmuxName: "par",
			PID: 300, ProcStart: recStart, Pane: "%3", SessionID: conv, Cwd: r.repo, StartedHere: true, StartedPane: "%3", StartedPID: 300, StartedDir: r.repo}
	}
	if state == "running" {
		// Seen alive by this run first, as a running agent is.
		polled(r.h, ownEntry(plain))
		syncTimes(r.st, 1)
	}

	sessions := []claudecode.Session{}
	if ownListed {
		sessions = append(sessions, claudecode.Session{SessionID: conv, PID: 300, State: claudecode.StateIdle})
	}
	sessions = append(sessions, claudecode.Session{SessionID: conv, PID: pid, State: claudecode.StateWorking})
	ids := idsOf(map[int]bool{300: true}, sessions...)
	probeID := ids[pid]
	if sameProc && pid != 300 {
		probeID = ids[pid] // the wrapped agent lists under its own pid
	}
	for i := range sessions {
		sessions[i].ID = ids[sessions[i].PID]
	}
	r.h.sessions = sessions

	probe := AgentEntry{Key: "claude:" + probeID, Runtime: tree.RuntimeClaude, ID: probeID, Name: "parent", State: "working",
		TmuxName: session, Pane: pane, PID: pid, ProcStart: probeStart, SessionID: conv, Cwd: r.repo}
	// The Agents view's start record (pane %3, pid 300, the start it read)
	// stands for a listing only when the journal rule of the origin table
	// says so: its pane on the same server, and the very process (or a
	// claude below it within the launch window).
	journal := tracking.JournalEntry{Pane: tracking.Pane{Server: r.h.server, Session: "par", ID: "%3", First: tracking.Proc{PID: 300, Start: recStart}}, Written: time.Now(), Project: "p"}
	sighting := tracking.Sighting{ListID: probeID, Conv: conv, Proc: tracking.Proc{PID: pid, Start: probeStart},
		Pane: tracking.Pane{Server: r.h.server, Session: session, ID: pane, First: tracking.Proc{PID: pid, Start: probeStart}}}
	if origin, _, _ := tracking.OriginOf(sighting, tracking.OriginFacts{Journal: []tracking.JournalEntry{journal}, OnServer: true}); origin == tracking.ByJournal {
		probe.StartedHere, probe.StartedPane, probe.StartedPID, probe.StartedDir = true, "%3", 300, r.repo
	}
	if session != "par" && !ownListed && !sameProc {
		probe.Outside, probe.TmuxSession, probe.PanePID = true, session, pid
	}
	entries := []AgentEntry{probe}
	if ownListed {
		entries = append(entries, ownEntry(ids[300]))
	}
	polled(r.h, entries...)
	// What the one tracking rule says of the listing before any poll judges
	// it (docs/reference/agent-tracking.md, internal/tracking): the record's
	// process (Yes), not decidable while no start time can be read (Unknown:
	// neither bound nor missed, and no node of its own), or another process.
	ix := r.h.TrackIndex()
	_, bindsTo, bound := ix.Record(tracking.Local, probeID)
	bound = bound && bindsTo == p.ID && !ix.Replaced(probeID)
	undecided := !bound && ix.Undecided(probeID)
	// The rule's answer must be the one the design gives, worked out here on
	// its own (not the rule checked against itself).
	if wantBound, wantUndecided, sure := matrixExpect(state, alive, pid, start, session, pane); sure && (bound != wantBound || undecided != wantUndecided) {
		t.Errorf("the rule says bound %v undecided %v, the design %v and %v", bound, undecided, wantBound, wantUndecided)
	}
	polls := 6
	if state == "just started" && alive {
		polls = 2 // the gap: fewer polls than it takes to judge a missing agent
	}
	syncTimes(r.st, polls)

	rec := r.h.tree.Get(p.ID)
	if rec == nil {
		t.Fatal("the record is gone")
	}
	var others, nodes []*tree.Node
	for _, n := range r.h.tree.State().Nodes {
		if n.Type != tree.NodeAgent || n.ID == r.child.ID { // the rig's own other agent
			continue
		}
		nodes = append(nodes, n)
		if !bound && n.ID != p.ID && n.Process.TmuxSession == "par" && n.Process.TmuxPane == "%3" && n.Process.TmuxPID == 300 {
			t.Errorf("another process's node records the agent's pane and pid: %+v", n)
		}
		if n.ID != p.ID && n.ClaudeID == probeID && n.Status != tree.StatusKilled && !n.Paused && !n.StoppedByRestart {
			others = append(others, n)
		}
	}
	if len(nodes) > 2 {
		t.Errorf("%d agent nodes, want at most the record and one for the listing", len(nodes))
	}
	if len(others) > 1 {
		t.Errorf("%d live nodes besides the record stand for the listing", len(others))
	}
	ended := rec.Status == tree.StatusKilled || rec.StoppedByRestart
	// A record just started again whose process is gone may still adopt a
	// listing in its own session (a record saved before its agent was listed can
	// name the pane tmux first gave it): TestAnAgentSavedBeforeItWasListedIsAdoptedAfterAReload.
	legacyAdopt := state == "just started" && !alive && session == "par" && !bound && !undecided
	switch {
	case state == "paused":
		if !rec.Paused || rec.Status == tree.StatusKilled {
			t.Errorf("the paused record changed: %+v", rec)
		}
		if bound {
			t.Errorf("a paused record was bound to a listing")
		}
	case state == "stopped":
		if !rec.StoppedByRestart || rec.Status == tree.StatusKilled {
			t.Errorf("the record stopped by a restart changed: %+v", rec)
		}
	case bound:
		if ended || rec.ClaudeID != probeID || len(others) != 0 {
			t.Errorf("the recorded process was split off its record: record %+v, others %v", rec, ids2(others))
		}
	case undecided:
		// Unknown neither binds nor counts as missing: the record waits, and
		// the listing gets no node until its start can be read.
		if ended || len(others) != 0 {
			t.Errorf("an undecided listing changed the record or got a node: record %+v, others %v", rec, ids2(others))
		}
	case alive:
		if ended {
			t.Errorf("the record of a live agent ended: %+v", rec)
		}
		if !sameProc && rec.ClaudeID == probeID && rec.ClaudeState == "working" {
			t.Errorf("another process landed on the record of a live agent")
		}
	case legacyAdopt:
		// The allowed exception (TestAnAgentSavedBeforeItWasListedIsAdoptedAfterAReload):
		// on the first poll the record, known by its tmux name, takes the listing
		// in its session, since its own recorded process is gone and can't prove
		// otherwise. The next polls hold the listing to the record's process: it
		// is another, so it gets its own node and the dead record ends.
		if !ended || len(others) != 1 {
			t.Errorf("the adopted listing kept the dead record running: record %+v, others %v", rec, ids2(others))
		}
	default:
		if !ended || rec.ClaudeState == "working" {
			t.Errorf("another process kept the dead agent's record running: %+v", rec)
		}
	}
}

func ids2(ns []*tree.Node) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.ID)
	}
	return out
}
