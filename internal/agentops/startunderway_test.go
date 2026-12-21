package agentops

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// A poll that comes between a resume's start in tmux and its answer (the
// resume watches the new claude for ResumeSettle before it records it) lists
// the new process while the record still holds the old one. It used to make
// a second record for that process, which held the agent's tmux name too:
// the agent's next start (a :restart right after) found two records on its
// name and went to NAME-2. The record is now the start's to write: the poll
// makes none meanwhile, and once the answer is written the record follows
// the listing, alone.
func TestAPollDuringAResumeMakesNoSecondRecord(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.cursor = r.child.ID
	cmd := r.st.PauseOrResume() // the claim is taken; tmux starts claude, its answer is still to come
	if cmd == nil {
		t.Fatalf("no resume: %q", r.h.notice)
	}
	msg := cmd() // claude runs in tmux now; the answer is not handled yet
	listing := AgentEntry{Key: "claude:new00001", Runtime: tree.RuntimeClaude, ID: "new00001", Name: "add-b", State: "idle",
		TmuxName: "add-b", PID: 7777, Pane: "%77", SessionID: "sess-C1", Cwd: r.cwt, StartedHere: true, StartedPane: "%77", StartedPID: 7777}
	polled(r.h, listing)
	syncTimes(r.st, 2)
	if holders := holdersOf(r, "add-b"); len(holders) != 1 || holders[0] != r.child.ID {
		t.Fatalf("records holding add-b while the resume runs: %v, want only %s", holders, r.child.ID)
	}

	drain(t, r.st, func() tea.Msg { return msg })
	syncTimes(r.st, 2)
	if holders := holdersOf(r, "add-b"); len(holders) != 1 || holders[0] != r.child.ID {
		t.Fatalf("records holding add-b after the resume: %v, want only %s", holders, r.child.ID)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused || n.Process.TmuxPID != 7777 {
		t.Errorf("the resumed record: %+v", n)
	}
}

// holdersOf is the agent records of the rig's tree that hold tmux name name
// (tracking.HoldsName's rule).
func holdersOf(r *foldRig, name string) []string { return holdersOfIn(r.h, name) }

func holdersOfIn(h *fakeHost, name string) []string {
	var out []string
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.Process.TmuxSession == name && !n.EndedByYou &&
			n.Status != tree.StatusKilled && n.Status != tree.StatusFolded {
			out = append(out, n.ID)
		}
	}
	return out
}

// During a start of the agent, the listings a poll sees in that moment: the
// new process in the record's own tmux name. Each start path takes a claim,
// and the poll asks the claim, whichever path took it.
func newProcessOf(name, conv, dir string, pid int, pane string) AgentEntry {
	return AgentEntry{Key: "claude:new-" + conv, Runtime: tree.RuntimeClaude, ID: "new-" + conv, Name: name, State: "idle",
		TmuxName: name, PID: pid, Pane: pane, SessionID: conv, Cwd: dir, StartedHere: true, StartedPane: pane, StartedPID: pid}
}

// pollDuringStart makes h's starts run a poll of listing (twice), and records
// which records held its tmux name then.
func pollDuringStart(st *State, h *fakeHost, listing AgentEntry, seen *[]string) {
	h.duringStart = func() {
		polled(h, listing)
		syncTimes(st, 2)
		*seen = holdersOfIn(h, listing.TmuxName)
	}
}

// A resume that starts fresh (the conversation has no transcript) or follows
// a /clear to a newer conversation lists under another conversation id than
// the one it claimed: the record holding its tmux name is claimed, and that
// is enough.
func TestAPollDuringAFreshResumeMakesNoSecondRecord(t *testing.T) {
	r := newFoldRig(t, true)
	r.paused(t)
	r.h.resumeFresh = true
	var during []string
	pollDuringStart(r.st, r.h, newProcessOf("add-b", "sess-NEW", r.cwt, 7777, "%77"), &during)
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 1 {
		t.Fatalf("no resume: %q", r.h.notice)
	}
	if len(during) != 1 || during[0] != r.child.ID {
		t.Fatalf("records holding add-b while the fresh resume ran: %v, want only %s", during, r.child.ID)
	}
	if holders := holdersOf(r, "add-b"); len(holders) != 1 || holders[0] != r.child.ID {
		t.Errorf("records holding add-b after it: %v", holders)
	}
}

// :restart claims each agent's conversation for its stop and start: a poll
// between its start in tmux and its answer makes no second record.
func TestAPollDuringARestartMakesNoSecondRecord(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{ownRestartRow(r)}
	var during []string
	pollDuringStart(r.st, r.h, newProcessOf("add-b", "sess-C1", r.cwt, 7777, "%77"), &during)
	r.beginRestart(t)
	r.press(t, "y")
	if len(r.h.resumes) != 1 || !strings.Contains(r.h.notice, "Restarted") {
		t.Fatalf("resumes %v, notice %q", r.h.resumes, r.h.notice)
	}
	if len(during) != 1 || during[0] != r.child.ID {
		t.Fatalf("records holding add-b while the restart ran: %v, want only %s", during, r.child.ID)
	}
}

// R keeps its claims in its own list (restoreClaims): a poll during a
// restore makes no second record either. After a reboot R restores many
// agents one after another, a gap each.
func TestAPollDuringARestoreMakesNoSecondRecord(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3)
	if !n.StoppedByRestart {
		t.Fatalf("not stopped by a restart: %+v", n)
	}
	var during []string
	pollDuringStart(st, h, newProcessOf("keen", "conv-a", n.ClaudeCwd, 8888, "%88"), &during)
	drain(t, st, st.BeginRestoreAll())
	drain(t, st, st.RestoreKey(keyOf("y")))
	if len(h.restores) != 1 {
		t.Fatalf("restores %v, notice %q", h.restores, h.notice)
	}
	if len(during) != 1 || during[0] != n.ID {
		t.Fatalf("records holding keen while R ran: %v, want only %s", during, n.ID)
	}
}

// Two Arbor windows on one home. Window A resumes the agent; window B, which
// has the same record (paused, as A saved it) and no claim of its own, polls
// while A's start runs. B's look at the claim in the shared home makes the
// record Starting, and tracking makes no record for A's new process.
func TestAnotherWindowsPollDuringAResumeMakesNoSecondRecord(t *testing.T) {
	twoWindowsDuringAResume(t, "sess-C1", false)
}

// The same with a resume that started fresh: the new process lists under a
// conversation of its own, and window B knows it as the record's start by
// its tmux name.
func TestAnotherWindowsPollDuringAFreshResumeMakesNoSecondRecord(t *testing.T) {
	twoWindowsDuringAResume(t, "sess-NEW", true)
}

func twoWindowsDuringAResume(t *testing.T, conv string, fresh bool) {
	t.Helper()
	r := newFoldRig(t, true)
	home := workspace.Open(t.TempDir())
	r.h.home = home
	r.h.resumeFresh = fresh
	r.paused(t)

	// Window B: the same records, read from what A saved.
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, r.h.tree.State()); err != nil {
		t.Fatal(err)
	}
	saved, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	stB, hB := newState(t, newFakeProvider("x"))
	if hB.tree, err = tree.NewManagerFromState(saved); err != nil {
		t.Fatal(err)
	}
	hB.home, hB.projectPath, hB.ws = home, r.repo, r.h.ws

	// B's journal has no entry for the new process, but its marks prove it
	// Arbor's own (tracking.OriginOf row 4): B lists it as started here.
	listing := newProcessOf("add-b", conv, r.cwt, 7777, "%77")
	var during []string
	nodesB := 0
	r.h.duringStart = func() {
		polled(hB, listing)
		syncTimes(stB, 2)
		during, nodesB = holdersOfIn(hB, "add-b"), agentNodeCount(hB)
	}
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 1 {
		t.Fatalf("no resume: %q", r.h.notice)
	}
	if len(during) != 1 || during[0] != r.child.ID || nodesB != 1 {
		t.Fatalf("window B's records holding add-b while A resumed: %v (%d agent records), want only %s", during, nodesB, r.child.ID)
	}
	if home.RestoreClaimed("sess-C1") {
		t.Error("the claim was not given back")
	}
	// Once the claim is back, B's poll goes by the record again: here B never
	// read A's answer, so the listing gets a record of its own at once (in
	// Arbor, B reads A's saved answer first and follows it).
	syncTimes(stB, 1)
	if agentNodeCount(hB) != 2 {
		t.Errorf("after the claim went back, B still holds the listing back: %d agent records", agentNodeCount(hB))
	}
}
