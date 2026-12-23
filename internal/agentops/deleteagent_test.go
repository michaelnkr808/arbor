package agentops

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tree"
)

// These tests cover d on an agent (deleteagent.go): one y/n, the agent's own
// process ended through the existing checked paths, the agent forgotten and
// never offered back by a restart, and the worktree and branch left alone.

// deleteRig is a top-level worktree agent Arbor started in tmux (session
// add-b, pane %5, process 4242) in a real git repo, with the cursor on it.
func deleteRig(t *testing.T) *foldRig {
	t.Helper()
	r := newFoldRig(t, true)
	r.h.cursor = r.child.ID
	return r
}

// ask presses d on the cursor's node and runs what it starts.
func (r *foldRig) askDelete(t *testing.T) {
	t.Helper()
	drain(t, r.st, r.st.BeginDeleteAgent())
	if !r.st.StopPending() {
		t.Fatalf("d did not ask; notice %q", r.h.notice)
	}
}

func (r *foldRig) answerDelete(t *testing.T, key string) {
	t.Helper()
	drain(t, r.st, r.st.StopKey(keyOf(key)))
}

func TestDAsksAndNOrEscChangeNothing(t *testing.T) {
	for _, answer := range []string{"n", "esc", "x"} {
		r := deleteRig(t)
		r.askDelete(t)
		prompt := r.st.StopPrompt()
		for _, want := range []string{"Delete branch: add b? y/n", "worktree and branch are kept"} {
			if !strings.Contains(prompt, want) {
				t.Errorf("prompt lacks %q: %q", want, prompt)
			}
		}
		if len(r.h.stopCalls) != 0 {
			t.Fatalf("asking stopped something: %v", r.h.stopCalls)
		}
		r.answerDelete(t, answer)
		if r.st.StopPending() || len(r.h.stopCalls) != 0 || len(r.h.deleted) != 0 {
			t.Errorf("%s: pending %v, stops %v, deleted %v", answer, r.st.StopPending(), r.h.stopCalls, r.h.deleted)
		}
		if n := r.h.tree.Get(r.child.ID); n.EndedByYou || n.Status == tree.StatusKilled || n.Process.TmuxPID != 4242 {
			t.Errorf("%s changed the node: %+v", answer, n)
		}
		if r.h.notice != "Not deleted" {
			t.Errorf("%s: notice %q", answer, r.h.notice)
		}
	}
}

// y on an agent Arbor started sends the checked stop (the recorded session,
// pane and process), marks the node ended by you, drops the row, and leaves the
// worktree and the branch. After a relaunch a restore does not offer it.
func TestYDeletesAnAgentArborStartedAndKeepsItsWorktreeAndBranch(t *testing.T) {
	r := deleteRig(t)
	r.askDelete(t)
	r.answerDelete(t, "y")
	if want := []string{"add-b %5 4242"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Fatalf("stops = %v, want %v", r.h.stopCalls, want)
	}
	n := r.h.tree.Get(r.child.ID)
	if !n.EndedByYou || n.Status != tree.StatusKilled || n.Paused || n.ResumeID != "" {
		t.Errorf("node = %+v", n)
	}
	if want := r.child.ID + " claude:C1 C1"; len(r.h.deleted) != 1 || r.h.deleted[0] != want {
		t.Errorf("the list was told %v, want %q", r.h.deleted, want)
	}
	if !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("the worktree or its branch was removed")
	}
	if want := "Deleted branch: add b. Its worktree and branch arbor/child are kept."; r.h.notice != want {
		t.Errorf("notice = %q, want %q", r.h.notice, want)
	}

	// A relaunch: the tree goes to disk and comes back, the agent is not listed,
	// and no number of polls turns it into "stopped by a restart".
	path := filepath.Join(t.TempDir(), "tree.json")
	if err := tree.Save(path, r.h.tree.State()); err != nil {
		t.Fatal(err)
	}
	state, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if r.h.tree, err = tree.NewManagerFromState(state); err != nil {
		t.Fatal(err)
	}
	back := r.h.tree.Get(r.child.ID)
	if back == nil || !back.EndedByYou {
		t.Fatalf("the deleted agent came back from disk as %+v", back)
	}
	polled(r.h)
	syncTimes(r.st, 6)
	if back.StoppedByRestart || len(r.st.RestoreNodes()) != 0 {
		t.Errorf("a restart would offer the deleted agent: %+v", back)
	}
	if cmd := r.st.BeginRestoreAll(); cmd != nil || r.st.RestorePending() || !strings.Contains(r.h.notice, "No agent was stopped by a restart") {
		t.Errorf("R offered something: pending %v, notice %q", r.st.RestorePending(), r.h.notice)
	}
}

func TestDeleteIsRefusedWhenTheListedAgentIsNotInTheRecordedPane(t *testing.T) {
	r := deleteRig(t)
	r.h.sources["claude:C1"] = SideSource{ListedPane: "%99"} // another pane now holds that name
	drain(t, r.st, r.st.BeginDeleteAgent())
	if r.st.StopPending() || !strings.Contains(r.h.notice, "can't confirm which running agent") {
		t.Errorf("pending %v, notice %q", r.st.StopPending(), r.h.notice)
	}
	r = deleteRig(t)
	r.h.sources = nil // not listed at all
	drain(t, r.st, r.st.BeginDeleteAgent())
	if r.st.StopPending() {
		t.Error("asked about an agent that is not listed")
	}
}

// A poll between d and y that makes the agent another process means y does
// nothing.
func TestYDoesNothingWhenTheAgentChangedAfterTheQuestion(t *testing.T) {
	r := deleteRig(t)
	r.askDelete(t)
	r.child.Process.TmuxPID = 5000 // re-recorded as another process
	r.answerDelete(t, "y")
	if len(r.h.stopCalls) != 0 || len(r.h.deleted) != 0 || r.h.tree.Get(r.child.ID).EndedByYou {
		t.Errorf("stops %v deleted %v", r.h.stopCalls, r.h.deleted)
	}
	if !strings.Contains(r.h.notice, "Not deleted") {
		t.Errorf("notice = %q", r.h.notice)
	}
	// And a cursor that moved to another node answers nothing.
	r = deleteRig(t)
	r.askDelete(t)
	r.h.cursor = tree.RootID
	r.answerDelete(t, "y")
	if len(r.h.stopCalls) != 0 {
		t.Errorf("stopped with the cursor elsewhere: %v", r.h.stopCalls)
	}
}

// The pane shown beside Arbor is put back before the stop, like a pause.
func TestDeleteShownAgentIsPutBackBeforeTheStop(t *testing.T) {
	r := deleteRig(t)
	r.h.shownPane = "%5"
	r.askDelete(t)
	r.answerDelete(t, "y")
	if want := []string{"hide", "stop"}; !reflect.DeepEqual(r.h.calls, want) {
		t.Errorf("calls = %v, want %v", r.h.calls, want)
	}
	if !r.h.tree.Get(r.child.ID).EndedByYou {
		t.Error("not deleted")
	}
}

// A refused stop forgets nothing: the agent is still running.
func TestAStopThatIsRefusedLeavesTheAgentAlone(t *testing.T) {
	r := deleteRig(t)
	r.h.stopErr = errors.New("that is not the agent Arbor started: pane %5 now runs another process")
	r.askDelete(t)
	r.answerDelete(t, "y")
	n := r.h.tree.Get(r.child.ID)
	if n.EndedByYou || n.Status == tree.StatusKilled || len(r.h.deleted) != 0 {
		t.Errorf("node = %+v, deleted %v", n, r.h.deleted)
	}
	if !strings.Contains(r.h.notice, "Not deleted") || !strings.Contains(r.h.notice, "another process") {
		t.Errorf("notice = %q", r.h.notice)
	}
	// A failed put-back stops nothing either.
	r = deleteRig(t)
	r.h.shownPane, r.h.hideErr = "%5", errors.New("tmux said no")
	r.askDelete(t)
	r.answerDelete(t, "y")
	if len(r.h.stopCalls) != 0 || r.h.tree.Get(r.child.ID).EndedByYou {
		t.Errorf("stopped anyway: %v", r.h.stopCalls)
	}
}

// An agent that had already ended by itself is still forgotten.
func TestAnAgentThatAlreadyEndedIsStillForgotten(t *testing.T) {
	r := deleteRig(t)
	r.h.stopText = "had already ended"
	r.askDelete(t)
	r.answerDelete(t, "y")
	if !r.h.tree.Get(r.child.ID).EndedByYou {
		t.Errorf("not forgotten; notice %q", r.h.notice)
	}
}

// ---- a session the owner started ----

func TestDOnAnAgentTheOwnerStartedAsksStronglyAndSignalsOnlyOnY(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.BeginDeleteAgent())
	if !st.StopPending() {
		t.Fatalf("no question; notice %q", h.notice)
	}
	prompt := st.StopPrompt()
	for _, want := range []string{"Delete proj? y/n", "started outside Arbor", "only its agent process ends", "your terminal stays"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q: %q", want, prompt)
		}
	}
	drain(t, st, st.StopKey(keyOf("n")))
	if len(h.outsideStops) != 0 || node.EndedByYou {
		t.Fatalf("n changed something: %v %+v", h.outsideStops, node)
	}
	drain(t, st, st.BeginDeleteAgent())
	drain(t, st, st.StopKey(keyOf("y")))
	if want := []outsideStopCall{{4242, startA}}; !reflect.DeepEqual(h.outsideStops, want) {
		t.Fatalf("signals = %v, want %v", h.outsideStops, want)
	}
	if len(h.stopCalls) != 0 {
		t.Errorf("a tmux pane was stopped: %v", h.stopCalls)
	}
	if !node.EndedByYou || node.Status != tree.StatusKilled || node.Outside || node.ResumeID != "" {
		t.Errorf("node = %+v", node)
	}
	if !strings.HasPrefix(h.notice, "Deleted proj.") || !strings.Contains(h.notice, "your terminal is as it was") {
		t.Errorf("notice = %q", h.notice)
	}
	// the stop did not make a resumable "stopped" line out of it
	if resumable(node) {
		t.Error("w could resume a deleted agent")
	}
}

func TestDOnAnAgentTheOwnerStartedIsRefusedForTwoLiveSessionsAndAFailedSignal(t *testing.T) {
	st, h, _ := adopted(t)
	h.outsideStopRefusal = "Two running sessions are in that conversation; end one of them first"
	drain(t, st, st.BeginDeleteAgent())
	if st.StopPending() || h.notice != h.outsideStopRefusal {
		t.Errorf("pending %v notice %q", st.StopPending(), h.notice)
	}
	st, h, node := adopted(t)
	h.outsideStopErr = errors.New("it was asked to stop but is still running")
	drain(t, st, st.BeginDeleteAgent())
	drain(t, st, st.StopKey(keyOf("y")))
	if node.EndedByYou || !strings.Contains(h.notice, "Not deleted") {
		t.Errorf("node %+v notice %q", node, h.notice)
	}
}

func TestAPollBetweenDAndYNeverMakesYSignalAnotherProcess(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.BeginDeleteAgent())
	polled(h, outsideEntry("sid-1", 5000, startB, "/work/repo", "idle")) // `claude --continue`: another process
	st.SyncClaudeNodes(time.Now())
	drain(t, st, st.StopKey(keyOf("y")))
	if len(h.outsideStops) != 0 {
		t.Fatalf("y signalled %v", h.outsideStops)
	}
	_ = node
}

// ---- nothing is running ----

func TestDOnAPausedOrRestartStoppedAgentOnlyForgetsIt(t *testing.T) {
	for name, prep := range map[string]func(*tree.Node){
		"paused":    func(n *tree.Node) { n.Paused = true },
		"restarted": func(n *tree.Node) { n.StoppedByRestart = true },
		"stopped w": func(n *tree.Node) { n.Paused, n.Kept = true, true; n.WorktreePath = "" },
		"no process": func(n *tree.Node) {
			n.Paused = true
			n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "", "", 0
		},
	} {
		r := deleteRig(t)
		prep(r.child)
		r.askDelete(t)
		if prompt := r.st.StopPrompt(); !strings.Contains(prompt, "Delete branch: add b? y/n") || !strings.Contains(prompt, "only forgets it") {
			t.Errorf("%s: prompt = %q", name, prompt)
		}
		r.answerDelete(t, "n")
		if r.h.tree.Get(r.child.ID).EndedByYou {
			t.Errorf("%s: n forgot it", name)
		}
		r.askDelete(t)
		r.answerDelete(t, "y")
		n := r.h.tree.Get(r.child.ID)
		if !n.EndedByYou || n.Paused || n.StoppedByRestart || n.Status != tree.StatusKilled {
			t.Errorf("%s: node = %+v", name, n)
		}
		if len(r.h.stopCalls) != 0 || len(r.h.outsideStops) != 0 || len(r.h.calls) != 0 {
			t.Errorf("%s: something was stopped: %v %v %v", name, r.h.stopCalls, r.h.outsideStops, r.h.calls)
		}
		if len(r.st.RestoreNodes()) != 0 {
			t.Errorf("%s: a restart would still offer it", name)
		}
	}
}

func TestDOnAnAgentWithoutAWorktreeSaysNothingAboutOne(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "term-a", "/p")
	n.Paused = true
	h.cursor = n.ID
	drain(t, st, st.BeginDeleteAgent())
	if strings.Contains(st.StopPrompt(), "worktree") {
		t.Errorf("prompt = %q", st.StopPrompt())
	}
	drain(t, st, st.StopKey(keyOf("y")))
	if h.notice != "Deleted keen." {
		t.Errorf("notice = %q", h.notice)
	}
}

// ---- refusals ----

func TestDRefusesWhatIsNotAnAgentThatCanBeEnded(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	h.cursor = tree.RootID
	if st.BeginDeleteAgent(); st.StopPending() || !strings.Contains(h.notice, "Only an agent") {
		t.Errorf("root: pending %v notice %q", st.StopPending(), h.notice)
	}
	// an agent nothing recorded about: Arbor can't tell which process it is
	plain, _ := h.tree.AddAgentNode(tree.RootID, "plain", tree.NodeAgent, "claude:P1")
	plain.ClaudeID, plain.AgentRuntime = "P1", tree.RuntimeClaude
	h.cursor = plain.ID
	if st.BeginDeleteAgent(); st.StopPending() || !strings.Contains(h.notice, "can't tell which process") {
		t.Errorf("plain: pending %v notice %q", st.StopPending(), h.notice)
	}
	// an agent that ended already
	plain.Status = tree.StatusKilled
	if st.BeginDeleteAgent(); st.StopPending() || !strings.Contains(h.notice, "ended already") {
		t.Errorf("ended: pending %v notice %q", st.StopPending(), h.notice)
	}
}

// A deleted agent's row is gone from the agent list because the list is told.
func TestDeletingTellsTheListWhichRowAndSessionWentAway(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n := ownAgent(t, h, "keen", "term-a", "/p")
	n.Paused = true
	h.cursor = n.ID
	drain(t, st, st.BeginDeleteAgent())
	drain(t, st, st.StopKey(keyOf("y")))
	if want := n.ID + " claude:term-a term-a"; len(h.deleted) != 1 || h.deleted[0] != want {
		t.Errorf("deleted = %v, want %q", h.deleted, want)
	}
}

// ---- an agent whose record Arbor lost ----

// lostRig is the delete rig after Arbor lost its tmux record of the agent: the
// node has no process recorded, but the list shows the process running in a
// pane of tmux, in the node's worktree, as an agent Arbor did not start.
func lostRig(t *testing.T) *foldRig {
	t.Helper()
	r := deleteRig(t)
	r.child.Process.TmuxSession, r.child.Process.TmuxPane, r.child.Process.TmuxPID = "", "", 0
	r.h.polled = true
	r.h.entries = []AgentEntry{{
		Key: "claude:C1", Runtime: tree.RuntimeClaude, ID: "C1", Name: "vis", TmuxName: "vis",
		Outside: true, PID: 555, ProcStart: "start-555", SessionID: "sess-C1", Cwd: r.cwt,
		Pane: "%9", PanePID: 99, TmuxSession: "vis",
	}}
	return r
}

func TestDOnAnAgentWithALostRecordAsksTheStrongerQuestion(t *testing.T) {
	r := lostRig(t)
	r.askDelete(t)
	p := r.st.StopPrompt()
	for _, want := range []string{"Arbor has no record of starting", "End it and take it off the list? Its conversation stays saved. y/n", "worktree and branch are kept"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q: %q", want, p)
		}
	}
	if len(r.h.outsideStops) != 0 {
		t.Error("asking ended something")
	}
	r.answerDelete(t, "n")
	if len(r.h.outsideStops) != 0 || r.h.tree.Get(r.child.ID).EndedByYou {
		t.Error("n changed something")
	}
}

func TestYOnAnAgentWithALostRecordEndsItsProcessAndDropsTheRow(t *testing.T) {
	r := lostRig(t)
	r.askDelete(t)
	r.answerDelete(t, "y")
	if want := []outsideStopCall{{555, "start-555"}}; !reflect.DeepEqual(r.h.outsideStops, want) {
		t.Fatalf("outside stops = %v, want %v", r.h.outsideStops, want)
	}
	if len(r.h.stopCalls) != 0 {
		t.Errorf("a tmux pane was stopped: %v", r.h.stopCalls)
	}
	n := r.h.tree.Get(r.child.ID)
	if !n.EndedByYou || n.Status != tree.StatusKilled || len(r.h.deleted) != 1 {
		t.Errorf("node %+v deleted %v", n, r.h.deleted)
	}
	if !exists(r.cwt) || !branchExists(t, r.repo, "arbor/child") {
		t.Error("the worktree or branch was removed")
	}
}

func TestDOnAnAgentWithALostRecordRefusesWhatItCannotProve(t *testing.T) {
	cases := map[string]func(r *foldRig){
		"not listed as outside": func(r *foldRig) { r.h.entries[0].Outside = false },
		"no pane":               func(r *foldRig) { r.h.entries[0].Pane = "" },
		"no process start":      func(r *foldRig) { r.h.entries[0].ProcStart = "" },
		"another folder":        func(r *foldRig) { r.h.entries[0].Cwd = "/somewhere/else" },
		"arbor's own session":   func(r *foldRig) { r.h.ownSession = "vis" },
		"not the adopted process": func(r *foldRig) {
			r.h.outsideStopRefusal = "That session has ended or been replaced"
		},
	}
	for name, mutate := range cases {
		r := lostRig(t)
		mutate(r)
		drain(t, r.st, r.st.BeginDeleteAgent())
		if r.st.StopPending() || len(r.h.outsideStops) != 0 || r.h.tree.Get(r.child.ID).EndedByYou {
			t.Errorf("%s: it asked or acted (notice %q)", name, r.h.notice)
		}
		if r.h.notice == "" {
			t.Errorf("%s: no reason given", name)
		}
	}
}
