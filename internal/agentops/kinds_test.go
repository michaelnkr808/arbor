package agentops

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The programs-table step: a record of a program other than Claude Code and Codex
// is never handled as Claude. "zzz" stands for a word Arbor does not know
// (a record a newer Arbor saved, say); "opencode" for a program the table
// knows whose agents Arbor can't start yet.

const unknownMsg = "Arbor doesn't know this program, so it does nothing with it"

// It never binds a Claude listing, not even one of the very process it
// records: the listing gets a node of its own, and the record keeps its own
// key. This build can't see an unknown program alive, so the poll never
// ends its record; an OpenCode record follows its row key, and with no
// OpenCode pane listed it ends as a Codex record does.
func TestAnotherProgramsRecordNeverBindsAClaudeListing(t *testing.T) {
	for _, word := range []string{"zzz", "opencode"} {
		for _, c := range []string{"direct", "legacy", "adopted", "wrong pane", "wrapped", "wrong server"} {
			follows, nodes, status := kindCase(t, word, c)
			wantStatus := tree.StatusIdle
			if word == "opencode" {
				wantStatus = tree.StatusKilled
			}
			if follows || nodes != 2 || status != wantStatus {
				t.Errorf("word %q, %s: follows %v, %d nodes, %v; want false, 2, %v", word, c, follows, nodes, status, wantStatus)
			}
		}
	}
}

// unknownRig is a record of the unknown program "zzz" Arbor started in tmux
// (session keen, pane %1, pid 100 at S1).
func unknownRig(t *testing.T) (*State, *fakeHost, *tree.Node) {
	t.Helper()
	_, h := newState(t, newFakeProvider("x"))
	h.server = "srv"
	n := ownAgent(t, h, "keen", "Z1", "/tmp/proj")
	n.AgentRuntime, n.ResumeID = "zzz", "conv-z"
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "keen", ID: "%1", First: tracking.Proc{PID: 100, Start: "S1"}}})
	h.sources = map[string]SideSource{agentKey(n): {ListedPane: "%1"}}
	h.cursor = n.ID
	return h.self, h, n
}

// Running with no listing, it stays as saved while ps finds its process,
// and still once its process is gone: this build can't see it alive, so the
// poll never ends it (only d forgets it). It is never asked about for a
// repair and is no restart candidate.
func TestAnUnknownProgramsRunningRecord(t *testing.T) {
	st, h, n := unknownRig(t)
	if got := agentKey(n); got != "unknown:Z1" {
		t.Errorf("key %q", got)
	}
	h.running = map[int]string{100: "S1"}
	polled(h)
	syncTimes(st, 30)
	if n.Status == tree.StatusKilled || agentNodeCount(h) != 1 {
		t.Fatalf("a running record ended: %v, %d nodes", n.Status, agentNodeCount(h))
	}
	if restartCandidate(n) || len(h.liveAsks) != 0 {
		t.Errorf("restart candidate %v, repair asked %v", restartCandidate(n), h.liveAsks)
	}
	h.running = map[int]string{}
	syncTimes(st, 6)
	if n.Status == tree.StatusKilled || agentNodeCount(h) != 1 {
		t.Errorf("a record whose process is gone was ended: %v, %d nodes", n.Status, agentNodeCount(h))
	}
	if n.StoppedByRestart {
		t.Error("it was marked stopped by a restart, which R would offer to bring back")
	}
}

// d on it asks ps and tmux right then, never the poll: while ps finds a
// process it recorded, or tmux still has its pane, d is refused with the
// table's reason and nothing is stopped; while ps or tmux can't be asked, d
// says which and a later try can work; once both find nothing of it, d asks
// the forget question and y, after asking again, forgets it with no stop. w
// (pause), P and f are refused with the table's reason.
func TestAnUnknownProgramsRunningRecordIsNotStopped(t *testing.T) {
	st, h, n := unknownRig(t)
	h.running, h.asked = map[int]string{}, map[int]bool{}
	h.psNow = map[int]string{100: "S1"}
	pressD(st)
	if st.agentDel != nil || h.notice != unknownMsg+". It still runs: quit it in its pane, then d forgets it" || len(h.stopCalls) != 0 {
		t.Errorf("delete: question %v, notice %q, stops %v", st.agentDel != nil, h.notice, h.stopCalls)
	}
	h.psNow, h.panesNow = map[int]string{}, []TmuxPane{{Session: "other", Pane: "%1"}}
	pressD(st)
	if st.agentDel != nil || h.notice != unknownMsg+". Its tmux pane is still open: quit it there, then d forgets it" {
		t.Errorf("pane open: question %v, notice %q", st.agentDel != nil, h.notice)
	}
	h.panesNow, h.psNowAsked = []TmuxPane{{Session: "keen", Pane: "%2"}}, map[int]bool{}
	pressD(st)
	if st.agentDel != nil || h.notice != "Arbor couldn't ask ps whether its process 100 still runs; try again in a moment" {
		t.Errorf("ps failed: question %v, notice %q", st.agentDel != nil, h.notice)
	}
	h.psNowAsked, h.panesErr = nil, errors.New("lost server")
	pressD(st)
	if st.agentDel != nil || h.notice != "Arbor couldn't ask tmux whether its pane is still open (lost server); try again in a moment" {
		t.Errorf("tmux failed: question %v, notice %q", st.agentDel != nil, h.notice)
	}
	h.panesErr, h.psNow = nil, map[int]string{100: "S2"}
	pressD(st)
	if st.agentDel == nil || st.agentDel.Kind != deleteUnseen || !strings.Contains(st.agentDeletePrompt(), "(it is not running; this only forgets it)") {
		t.Fatalf("gone: no forget question: %q", h.notice)
	}
	reads := h.nowReads
	answerY(st)
	if !n.EndedByYou || len(h.stopCalls) != 0 || h.nowReads != reads+2 {
		t.Errorf("forgotten %v, stops %v, reads on y %d", n.EndedByYou, h.stopCalls, h.nowReads-reads)
	}
	for _, c := range []struct {
		name string
		set  func(n *tree.Node)
	}{
		{"its pane's process runs with no agent process recorded", func(n *tree.Node) { n.Process.AgentPID, n.Process.ClaudeStart = 0, "other" }},
		{"its pane's process runs while its own process is gone", func(n *tree.Node) { n.Process.AgentPID, n.Process.AgentStart = 200, "S9" }},
	} {
		st, h, n := unknownRig(t)
		c.set(n)
		h.psNow = map[int]string{100: "S1"}
		pressD(st)
		if st.agentDel != nil || !strings.Contains(h.notice, "It still runs") {
			t.Errorf("%s: question %v, notice %q", c.name, st.agentDel != nil, h.notice)
		}
	}
	st, h, n = unknownRig(t)
	h.running = map[int]string{100: "S1"}
	if _, why := st.planPause(n, false); why != unknownMsg {
		t.Errorf("pause in the folder: %q", why)
	}
	n.WorktreePath, n.WorktreeBranch, n.BaseBranch = "/w/keen", "arbor/keen", "main"
	if _, why := st.planOwn(n, false); why != unknownMsg {
		t.Errorf("pause, ship or fold in its worktree: %q", why)
	}
}

func pressD(st *State) {
	run(st, st.BeginDeleteAgent())
}

func answerY(st *State) {
	run(st, st.agentDeleteKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}))
}

func run(st *State, cmd tea.Cmd) {
	if cmd != nil {
		st.Update(cmd())
	}
}

func TestAnUnknownRecordWithAPaneAndNoProcessThisBuildReadsIsForgottenOnlyOnceItsPaneIsGone(t *testing.T) {
	st, h, n := unknownRig(t)
	n.Process.TmuxPID, n.Process.PaneStart, n.Process.AgentPID, n.Process.ClaudePID = 0, "", 0, 0
	h.panesNow = []TmuxPane{{Session: "keen", Pane: "%1"}}
	pressD(st)
	if st.agentDel != nil || !strings.Contains(h.notice, "Its tmux pane is still open") {
		t.Fatalf("pane open: question %v, notice %q", st.agentDel != nil, h.notice)
	}
	h.panesNow = []TmuxPane{{Session: "keen", Pane: "%7"}}
	pressD(st)
	if st.agentDel == nil || !strings.Contains(st.agentDeletePrompt(), "it is not running") {
		t.Fatalf("pane gone: no question: %q", h.notice)
	}
	h.panesNow = []TmuxPane{{Session: "keen", Pane: "%1"}}
	answerY(st)
	if n.EndedByYou || h.notice != "Not deleted: "+unknownMsg+". Its tmux pane is still open: quit it there, then d forgets it" {
		t.Errorf("its pane came back before y: forgotten %v, notice %q", n.EndedByYou, h.notice)
	}
	h.panesNow = nil
	pressD(st)
	answerY(st)
	if !n.EndedByYou || len(h.stopCalls) != 0 {
		t.Errorf("forgotten %v, stops %v", n.EndedByYou, h.stopCalls)
	}
	st, h, n = unknownRig(t)
	n.Process = tree.Process{TmuxSession: "keen"}
	h.panesNow = []TmuxPane{{Session: "keen"}}
	pressD(st)
	if st.agentDel != nil || !strings.Contains(h.notice, "Its tmux pane is still open") {
		t.Errorf("session open with no pane recorded: question %v, notice %q", st.agentDel != nil, h.notice)
	}
	st, h, n = unknownRig(t)
	n.Process = tree.Process{}
	h.panesErr, h.psNowAsked = errors.New("unused"), map[int]bool{}
	pressD(st)
	answerY(st)
	if !n.EndedByYou || h.nowReads != 0 {
		t.Errorf("no pane and no process: forgotten %v, reads %d", n.EndedByYou, h.nowReads)
	}
}

func TestAnUnknownRecordWhoseProcessesThePollNeverReadsIsCheckedWhenDIsPressed(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(n *tree.Node)
		pid  int
	}{
		{"outside, only its own process", func(n *tree.Node) {
			n.Outside, n.Process = true, tree.Process{ClaudePID: 300, ClaudeStart: "C1"}
		}, 300},
		{"its own process is not the pane's", func(n *tree.Node) {
			n.Process.TmuxPID, n.Process.PaneStart, n.Process.ClaudePID, n.Process.ClaudeStart = 100, "S1", 300, "C1"
		}, 300},
	} {
		st, h, n := unknownRig(t)
		c.set(n)
		h.running, h.asked = map[int]string{}, map[int]bool{}
		h.psNow = map[int]string{c.pid: "C1"}
		pressD(st)
		if st.agentDel != nil || !strings.Contains(h.notice, "It still runs") {
			t.Errorf("%s: running: question %v, notice %q", c.name, st.agentDel != nil, h.notice)
		}
		h.psNow = map[int]string{c.pid: "C2"}
		pressD(st)
		answerY(st)
		if !n.EndedByYou || len(h.stopCalls) != 0 || len(h.outsideStops) != 0 {
			t.Errorf("%s: reused pid: forgotten %v (notice %q), stops %v %v", c.name, n.EndedByYou, h.notice, h.stopCalls, h.outsideStops)
		}
	}
}

// Paused (or stopped by a restart), it is only forgotten: d asks the usual
// question and y forgets the record with no stop; :restart and w refuse it
// with the table's reason.
func TestAPausedUnknownRecordIsOnlyForgotten(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		st, h, n := unknownRig(t)
		n.Paused, n.StoppedByRestart = !stopped, stopped
		if _, why := st.planPause(n, false); why != unknownMsg {
			t.Errorf("stopped %v: w: %q", stopped, why)
		}
		state := "paused"
		if stopped {
			state = "stopped by a restart"
		}
		run := st.planRestart([]RestartRow{{Key: "node:p1:" + n.ID, Name: "keen", Runtime: "zzz", NodeRow: true, State: state}, {Key: "node:p1:x" + n.ID, Name: "keen", Runtime: "zzz", NodeRow: true, State: "state unknown"}})
		if len(run.Items) != 0 || len(run.Skipped) != 2 || run.Skipped[0].Why != unknownMsg || run.Skipped[1].Why != unknownMsg {
			t.Errorf("stopped %v: restart items %v skipped %+v", stopped, run.Items, run.Skipped)
		}
		st.BeginDeleteAgent()
		if st.agentDel == nil || st.agentDel.Kind != deleteForget || !strings.Contains(st.agentDeletePrompt(), "this only forgets it") {
			t.Fatalf("stopped %v: no forget question: %q", stopped, h.notice)
		}
		if cmd := st.agentDeleteKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); cmd != nil {
			cmd()
		}
		if g := h.tree.Get(n.ID); len(h.stopCalls) != 0 || g == nil || g.Status != tree.StatusKilled || !g.EndedByYou || len(h.deleted) != 1 {
			t.Errorf("stopped %v: stops %v, node %+v, deleted %v", stopped, h.stopCalls, h.tree.Get(n.ID), h.deleted)
		}
	}
}

// A record of an unknown program known by a tmux-named id is never the
// "started, not listed yet" node a Claude listing in that session takes.
func TestAnUnknownRecordIsNotTakenByATmuxName(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	n, err := h.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime = "tmux:keen", true, "zzz"
	if got := agentKey(n); got != "unknown:tmux:keen" {
		t.Fatalf("key %q", got)
	}
	polled(h, AgentEntry{Key: "claude:S1", Runtime: tree.RuntimeClaude, ID: "S1", Name: "keen", State: "idle", TmuxName: "keen", SessionID: "conv"})
	syncTimes(st, 2)
	if n.LiveKey == "claude:S1" || agentNodeCount(h) != 2 {
		t.Errorf("the unknown record took the Claude listing: key %q, %d nodes", n.LiveKey, agentNodeCount(h))
	}
}

// Rows of records carry the record's own word now (agentsview
// RestartRows). A paused or stopped Codex record's row says what it said
// when it carried Claude's word; a listed Codex agent is still "a Codex
// agent".
func TestACodexRecordsRowKeepsItsRestartReason(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	run := h.self.planRestart([]RestartRow{
		{Key: "node:p1:1.1", Name: "sleeper", Runtime: tree.RuntimeCodex, NodeRow: true, State: "paused"},
		{Key: "node:p1:1.2", Name: "stopped", Runtime: tree.RuntimeCodex, NodeRow: true, State: "stopped by a restart"},
		{Key: "codex:cx", Name: "cx", Runtime: tree.RuntimeCodex, State: "idle", TmuxName: "cx"},
	})
	var got []string
	for _, s := range run.Skipped {
		got = append(got, s.Name+": "+s.Why)
	}
	want := []string{"sleeper: paused already (w resumes it)", "stopped: stopped by a restart", "cx: Arbor has no record of this Codex agent in Proj"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("skipped %q, want %q", got, want)
	}
}

// repairStale never points an unknown program's record at a live Claude
// process: not when the recorded process is gone, and not when its pid now
// runs something else (a reused pid). The same rig with Claude's word is
// repaired, so the rig reaches the repair.
func TestRepairStaleLeavesAnUnknownRecordAlone(t *testing.T) {
	for _, c := range []struct {
		name    string
		running map[int]string
	}{
		{"process gone", map[int]string{}},
		{"pid reused", map[int]string{100: "S9"}},
	} {
		for _, word := range []string{"zzz", tree.RuntimeClaude} {
			st, h, n := unknownRig(t)
			n.AgentRuntime = word
			h.running = c.running
			h.live = map[string]LiveProcess{n.ID: {PID: 200, Pane: "%2", Session: "keen", Start: "S2"}}
			changed := st.repairStale()
			repaired := n.Process.TmuxPID == 200 || n.Process.TmuxPane == "%2"
			if word == tree.RuntimeClaude {
				if !changed || !repaired {
					t.Errorf("%s: the Claude control was not repaired (changed %v, pane %q pid %d)", c.name, changed, n.Process.TmuxPane, n.Process.TmuxPID)
				}
				continue
			}
			if changed || repaired || len(h.liveAsks) != 0 {
				t.Errorf("%s: an unknown record was repaired: changed %v, asked %v, pane %q pid %d", c.name, changed, h.liveAsks, n.Process.TmuxPane, n.Process.TmuxPID)
			}
		}
	}
}

// w's resume asks the table itself: a program w can't pause and resume is
// refused there (not only by planPause before it), so its record is never
// resumed as Claude; Claude Code and Codex resume with their own word.
func TestResumeRefusesAProgramItCantResume(t *testing.T) {
	for saved, want := range map[string]string{"": "claude", tree.RuntimeClaude: "claude", tree.RuntimeCodex: "codex", "zzz": "", "opencode": "opencode"} {
		runtime, why := resumeProgram(saved)
		if runtime != want || (want == "") != (why != "") {
			t.Errorf("word %q: runtime %q, why %q", saved, runtime, why)
		}
	}
	if _, why := resumeProgram("zzz"); why != unknownMsg {
		t.Errorf("an unknown program's refusal: %q", why)
	}
	st, h, n := unknownRig(t)
	n.Paused = true
	if cmd := st.startResume(n); cmd != nil || h.notice != unknownMsg || st.fold != nil {
		t.Errorf("w resumed an unknown program's record: cmd %v, notice %q", cmd != nil, h.notice)
	}
}

// A record of a program this build can't see alive (one Arbor does not
// know) is a later Arbor's: the
// poll (SyncClaudeNodes, which runs repairStale first) and the pass after a
// reopen (an engine that has seen nothing yet) never end, rewrite or remove
// it, with its process alive or gone, with a live process offered for a
// repair, and with a Claude listing of the very process it records. Its
// saved bytes stay the same.
func TestARecordThisBuildCantSeeIsNeverChanged(t *testing.T) {
	for _, word := range []string{"zzz"} {
		for _, alive := range []bool{true, false} {
			for _, reopen := range []bool{false, true} {
				st, h, n := unknownRig(t)
				n.AgentRuntime = word
				before, err := json.Marshal(n)
				if err != nil {
					t.Fatal(err)
				}
				h.running = map[int]string{}
				if alive {
					h.running[100] = "S1"
				}
				h.live = map[string]LiveProcess{n.ID: {PID: 200, Pane: "%2", Session: "keen", Start: "S2"}}
				if !reopen {
					st.markSeen(n) // this run saw it before
				}
				polled(h, listedOwn("keen", "conv-z", "S1", "/tmp/proj")) // a Claude listing of its very process
				syncTimes(st, 30)
				after, _ := json.Marshal(h.tree.Get(n.ID))
				if !bytes.Equal(before, after) {
					t.Errorf("word %q alive %v reopen %v: the record changed:\n%s\n%s", word, alive, reopen, before, after)
				}
				if len(h.liveAsks) != 0 || h.misses[n.ID] != 0 {
					t.Errorf("word %q alive %v reopen %v: repair asked %v, misses %d", word, alive, reopen, h.liveAsks, h.misses[n.ID])
				}
			}
		}
	}
}

// u never folds or cleans up an agent of a program the table does not let
// it work on (Branch): it refuses before its question, for a running,
// paused or restart-stopped record, and its worktree, its branch and its
// record stay as they were. A record rewritten to such a program while
// u's question is open (another window) is refused at y, before anything
// is merged or removed. Claude Code's fold is the control.
func TestFoldRefusesAProgramItCantWorkOn(t *testing.T) {
	for _, word := range []string{"zzz", tree.RuntimeClaude} {
		for _, state := range []string{"running", "paused", "stopped"} {
			r := newFoldRig(t, true)
			c := r.child
			c.AgentRuntime = word
			c.Paused, c.StoppedByRestart = state == "paused", state == "stopped"
			before, _ := json.Marshal(c)
			tip := git(t, r.repo, "rev-parse", c.WorktreeBranch)
			r.h.cursor = c.ID
			drain(t, r.st, r.st.StartFold())
			after, _ := json.Marshal(r.h.tree.Get(c.ID))
			if word == tree.RuntimeClaude {
				if state == "running" && !r.st.AgentFoldOpen() {
					t.Errorf("claude %s: u did not ask: %q", state, r.h.notice)
				}
				continue
			}
			want := unknownMsg
			if r.st.AgentFoldOpen() || r.h.notice != want {
				t.Errorf("%s %s: fold open %v, notice %q", word, state, r.st.AgentFoldOpen(), r.h.notice)
			}
			if !exists(r.cwt) || !branchExists(t, r.repo, c.WorktreeBranch) || git(t, r.repo, "rev-parse", c.WorktreeBranch) != tip || !bytes.Equal(before, after) {
				t.Errorf("%s %s: worktree %v, branch %v, record changed %v", word, state, exists(r.cwt), branchExists(t, r.repo, c.WorktreeBranch), !bytes.Equal(before, after))
			}
		}
	}
	// The record rewritten while the question is open: y refuses.
	r := newFoldRig(t, true)
	r.h.cursor = r.child.ID
	drain(t, r.st, r.st.StartFold())
	if !r.st.AgentFoldOpen() {
		t.Fatalf("u did not ask: %q", r.h.notice)
	}
	r.child.AgentRuntime = "zzz"
	drain(t, r.st, r.st.AgentFoldKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}))
	if r.st.AgentFoldOpen() || r.h.notice != unknownMsg || !exists(r.cwt) || !branchExists(t, r.repo, r.child.WorktreeBranch) || r.child.Status == tree.StatusFolded {
		t.Errorf("y on a record rewritten meanwhile: open %v, notice %q, folded %v", r.st.AgentFoldOpen(), r.h.notice, r.child.Status == tree.StatusFolded)
	}
}

// u on an agent whose parent merged it opens the finish question; a record
// rewritten to a program u can't work on while it is open is refused at y by
// the plan made again right before (planFoldOpts), the only gate on this path:
// nothing is stopped, the worktree and branch stay, the record is not folded.
func TestFinishRefusesAProgramRewrittenWhileItAsks(t *testing.T) {
	r := askedRig(t)
	openFinish(t, r)
	r.child.AgentRuntime = "zzz"
	r.press(t, "y")
	if want := "Not finished: " + unknownMsg + "; nothing changed"; r.st.AgentFoldOpen() || r.h.notice != want {
		t.Errorf("y: open %v, notice %q, want %q", r.st.AgentFoldOpen(), r.h.notice, want)
	}
	if len(r.h.stopCalls) != 0 || !exists(r.cwt) || !branchExists(t, r.repo, r.child.WorktreeBranch) || r.child.Status == tree.StatusFolded {
		t.Errorf("stops %v, worktree %v, branch %v, folded %v", r.h.stopCalls, exists(r.cwt), branchExists(t, r.repo, r.child.WorktreeBranch), r.child.Status == tree.StatusFolded)
	}
}

// R never counts or names a record of a program it can't bring back: with
// only such records stopped it says why without asking; beside a Claude
// one it asks about the Claude one alone. Its restore refuses it too (no
// worktree to stop it first), so it is never resumed as a Claude agent.
func TestRestoreLeavesOutAProgramItCantBringBack(t *testing.T) {
	for _, word := range []string{"zzz", "opencode", tree.RuntimeCodex} {
		_, h := newState(t, newFakeProvider("x"))
		st := h.self
		n := ownAgent(t, h, "cm", "term-z", "/p")
		n.AgentRuntime, n.ResumeID, n.StoppedByRestart = word, "conv-z", true
		st.beginRestoreAll()
		want := "No agent can be restored: cm: " + unknownMsg
		if word == "opencode" {
			want = "No agent can be restored: cm: Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"
		}
		if word == tree.RuntimeCodex {
			want = "No agent can be restored: cm: Arbor can't yet tell which Codex conversation is this agent's when the folder is shared"
		}
		if st.RestorePending() || h.notice != want {
			t.Errorf("%s alone: asked %v, notice %q", word, st.RestorePending(), h.notice)
		}
		if _, why := st.restoreItemFor(n); !strings.HasPrefix(why, "cm: ") || why == "" {
			t.Errorf("%s: restore %q", word, why)
		}
		c := ownAgent(t, h, "keen", "term-a", "/p")
		c.AgentRuntime, c.ResumeID, c.StoppedByRestart = tree.RuntimeClaude, "conv-a", true
		st.beginRestoreAll()
		if q := st.RestorePrompt(); !st.RestorePending() || !strings.HasPrefix(q, "Restore 1 agent? y/n (keen;") || strings.Contains(q, "cm") {
			t.Errorf("%s beside a Claude one: asked %v: %q", word, st.RestorePending(), q)
		}
	}
}

func TestRestoreBringsBackTheClaudeRecordAndNotTheCodexOne(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	cx := ownAgent(t, h, "cx", "term-x", t.TempDir())
	cx.AgentRuntime, cx.ResumeID, cx.StoppedByRestart = tree.RuntimeCodex, "conv-x", true
	c := ownAgent(t, h, "keen", "term-a", t.TempDir())
	c.AgentRuntime, c.ResumeID, c.StoppedByRestart = tree.RuntimeClaude, "conv-a", true
	polled(h)
	drain(t, st, st.BeginRestoreAll())
	drain(t, st, st.RestoreKey(keyOf("y")))
	if len(h.restores) != 1 || h.restores[0].ID != "conv-a" || h.restores[0].Runtime != tree.RuntimeClaude {
		t.Errorf("restores %+v", h.restores)
	}
	if c.StoppedByRestart || !cx.StoppedByRestart {
		t.Errorf("claude record stopped %v, codex record stopped %v", c.StoppedByRestart, cx.StoppedByRestart)
	}
}

func TestRestoreIgnoresAFoldedRecordSavedStoppedByARestart(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	scratch := tree.NewManager("root")
	n, err := scratch.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime, n.ResumeID = "term-a", true, tree.RuntimeClaude, "conv-a"
	n.Process.TmuxSession, n.ClaudeCwd = "keen", t.TempDir()
	n.Status, n.StoppedByRestart = tree.StatusFolded, true
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, scratch.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if h.tree, err = tree.NewManagerFromState(loaded); err != nil {
		t.Fatal(err)
	}
	polled(h)
	if got := st.RestoreNodes(); len(got) != 0 {
		t.Errorf("R offers %d folded records", len(got))
	}
	st.beginRestoreAll()
	if st.RestorePending() || h.notice != "No agent was stopped by a restart" {
		t.Errorf("asked %v, notice %q", st.RestorePending(), h.notice)
	}
}

// :restart's "for example" names an agent of a program Arbor knows when
// there is one, and an unknown one only when every skipped agent is.
func TestRestartAllExampleIsAKnownProgramsFirst(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	polled(h)
	unknownRow := RestartRow{Key: "node:p1:1.1", Name: "cm", Runtime: "zzz", NodeRow: true, State: "paused"}
	claudeRow := RestartRow{Key: "node:p1:1.2", Name: "keen", Runtime: tree.RuntimeClaude, NodeRow: true, State: "paused"}
	h.restartRows = []RestartRow{unknownRow, claudeRow}
	st.BeginRestartAll()
	if !strings.Contains(h.notice, "2 agents skipped, for example keen: paused already (w resumes it)") {
		t.Errorf("both: %q", h.notice)
	}
	h.restartRows = []RestartRow{unknownRow}
	st.BeginRestartAll()
	if !strings.Contains(h.notice, "1 agent skipped, for example cm: "+unknownMsg) {
		t.Errorf("only the unknown one: %q", h.notice)
	}
}

// w asks the table before any of its paths: an agent of a program it can't
// pause (one Arbor does not know, OpenCode) is never stopped, resumed or
// restored, adopted or not; a paused or stopped one gets the bring-back
// reason, a running one the pause reason. Nothing is asked and no start is
// claimed.
func TestPauseOrResumeAsksTheTableFirst(t *testing.T) {
	for _, c := range []struct {
		word, state, want string
	}{
		{"zzz", "running", unknownMsg},
		{"zzz", "adopted", unknownMsg},
		{"zzz", "paused", unknownMsg},
		{"zzz", "stopped", unknownMsg},
		{"opencode", "running", "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"},
		{"opencode", "adopted", "Arbor didn't start this OpenCode agent, so it doesn't know which OpenCode session it is in"},
		{"opencode", "paused", "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"},
		{"opencode", "stopped", "Arbor doesn't know which OpenCode session it is in: it was started without a session id of Arbor's (an older Arbor started it), so Arbor will not guess one"},
	} {
		st, h, n := unknownRig(t)
		n.AgentRuntime = c.word
		switch c.state {
		case "adopted":
			n.Outside = true
			n.Process = tree.Process{ClaudePID: 100, ClaudeStart: "S1"}
		case "paused":
			n.Paused = true
		case "stopped":
			n.StoppedByRestart = true
		}
		if cmd := st.PauseOrResume(); cmd != nil || h.notice != c.want || st.stopNode != "" || st.fold != nil || len(h.stopCalls) != 0 {
			t.Errorf("%s %s: cmd %v, notice %q, question %q, stops %v", c.word, c.state, cmd != nil, h.notice, st.stopNode, h.stopCalls)
		}
	}
}

// An ended record of such a program that nothing keeps (not kept, no
// children) is not removed by the poll either: only d forgets it.
func TestAnEndedRecordThisBuildCantSeeIsNotRemoved(t *testing.T) {
	for _, word := range []string{"zzz"} {
		st, h, n := unknownRig(t)
		n.AgentRuntime, n.Kept, n.Status = word, false, tree.StatusKilled
		polled(h)
		syncTimes(st, 6)
		if h.tree.Get(n.ID) == nil {
			t.Errorf("%s: an ended record was removed by the poll", word)
		}
	}
}
