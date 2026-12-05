package agentops

import (
	"errors"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// Three bugs in daily actions a user found before the fixes: w right after a :restart said Arbor had no record of the
// agent, R right after Arbor was opened again said nothing was stopped, and w
// refused an agent working in the project folder itself.

// w right after a :restart: the agent was started again under its tmux name
// and the list still shows the listing from before, with Arbor's record of
// the new start. The row is that agent's, and w pauses the new process.
func TestWRightAfterARestartPausesTheAgentStartedAgain(t *testing.T) {
	r := newFoldRig(t, true)
	listedProcessGone = func(pid int) bool { return pid == 4242 } // the old process the restart stopped
	t.Cleanup(func() {
		listedProcessGone = func(pid int) bool { return pid > 1 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	})
	r.h.restartRows = []RestartRow{ownRestartRow(r)}
	if r.h.running == nil {
		r.h.running = map[int]string{}
	}
	r.h.running[7777] = "S7777" // the new process runs: the restart reads its identity (an unknown one refuses w: unknown_identity_test.go)
	r.beginRestart(t)
	r.press(t, "y")
	if !strings.Contains(r.h.notice, "Restarted 1 agent") {
		t.Fatalf("notice %q", r.h.notice)
	}
	// The poll from before the restart ended: the old process (pane %5, pid
	// 4242), with the start record of the new one (pane %77, pid 7777). The
	// old process is not the one the start record names, so the Agents view
	// takes it for one Arbor did not start (as a live run showed).
	stale := AgentEntry{Key: "claude:C1", Runtime: tree.RuntimeClaude, ID: "C1", Name: "own", State: "idle", TmuxName: "add-b",
		Outside: true, PID: 4242, Pane: "%5", SessionID: "sess-C1", Cwd: r.cwt, StartedHere: true, StartedPane: "%77", StartedPID: 7777}
	polled(r.h, stale)
	if got := r.st.StartedAgainNode("claude:C1"); got != r.child.ID {
		t.Fatalf("the row of the agent started again finds node %q, want %q", got, r.child.ID)
	}
	r.h.stopCalls, r.h.sources = nil, nil // the listing of the new process is not there yet
	r.pause(t)
	if !r.st.AgentFoldOpen() || r.st.fold.Mode != modePause {
		t.Fatalf("no pause question right after the restart: notice %q", r.h.notice)
	}
	r.press(t, "y")
	if want := []string{"add-b %77 7777"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops %v, want %v: only the new process Arbor started", r.h.stopCalls, want)
	}
	n := r.h.tree.Get(r.child.ID)
	if !n.Paused || n.ResumeID != "sess-C1" {
		t.Errorf("paused %v resume id %q (notice %q)", n.Paused, n.ResumeID, r.h.notice)
	}
	// w again at once, on the same row (the list has not been built again):
	// it is still that agent, and w resumes it.
	if got := r.st.StartedAgainNode("claude:C1"); got != r.child.ID {
		t.Fatalf("the row of the agent paused right after its restart finds node %q", got)
	}
	r.h.resumes = nil
	r.pause(t)
	if len(r.h.resumes) != 1 || r.h.resumes[0].ID != "sess-C1" || r.h.resumes[0].Dir != r.cwt {
		t.Errorf("resumes %+v, notice %q", r.h.resumes, r.h.notice)
	}

	// The row may also be the conversation's ended session, which is in no
	// entry: its conversation names the agent too.
	r2 := newFoldRig(t, true)
	r2.h.restartRows = []RestartRow{ownRestartRow(r2)}
	r2.beginRestart(t)
	r2.press(t, "y")
	polled(r2.h, AgentEntry{Key: "tmux:add-b", Runtime: tree.RuntimeClaude, Name: "add-b", TmuxName: "add-b"}) // its "starting" row
	r2.h.sessions = []claudecode.Session{{ID: "term-C1", SessionID: "sess-C1", Cwd: r2.cwt}}
	if got := r2.st.StartedAgainNode("claude:term-C1"); got != r2.child.ID {
		t.Errorf("the ended session's row finds node %q, want %q", got, r2.child.ID)
	}
	// Another conversation, another tmux session or another folder is not
	// this agent.
	for name, e := range map[string]AgentEntry{
		"another conversation": func() AgentEntry { o := stale; o.SessionID = "someone-else"; return o }(),
		"another session":      func() AgentEntry { o := stale; o.TmuxName = "other"; return o }(),
		"another folder":       func() AgentEntry { o := stale; o.Cwd = t.TempDir(); return o }(),
	} {
		polled(r2.h, e)
		if got := r2.st.StartedAgainNode("claude:C1"); got != "" {
			t.Errorf("%s found node %q", name, got)
		}
	}
}

// folderRig is the rig's parent: an agent Arbor started in the project
// folder (session par, pane %3, pid 300), listed and idle, with flags and a
// permission mode recorded.
func folderRig(t *testing.T) (*foldRig, *tree.Node) {
	t.Helper()
	r := newFoldRigMode(t, rigProjectParent)
	p := r.parent
	p.Process.TmuxSession, p.Process.TmuxPane, p.Process.TmuxPID, p.ClaudeCwd = "par", "%3", 300, r.repo
	p.AgentFlags, p.AgentPermission, p.SkipPermissions = "--verbose", "acceptEdits", true
	r.h.sources = map[string]SideSource{"claude:P1": {Fork: "sess-P1", Folder: r.repo, ListedPane: "%3"}}
	r.h.cursor = p.ID
	return r, p
}

// w on an agent in the project folder pauses it: its process stops, its
// record and conversation stay, nothing is committed and no folder or branch
// changes. w again resumes it in the same folder, the same conversation.
func TestWPausesAndResumesAnAgentInTheProjectFolder(t *testing.T) {
	r, p := folderRig(t)
	write(t, r.repo+"/wip.txt", "not mine to commit\n")
	head, status := git(t, r.repo, "rev-parse", "HEAD"), git(t, r.repo, "status", "--porcelain")
	drain(t, r.st, r.st.PauseOrResume())
	if !r.st.AgentFoldOpen() || r.st.fold.Mode != modePause {
		t.Fatalf("no pause question for an agent in the project folder: notice %q", r.h.notice)
	}
	if !strings.Contains(r.h.notice, "nothing is committed") {
		t.Errorf("question %q", r.h.notice)
	}
	view := r.st.AgentFoldView()
	for _, want := range []string{"Pause parent?", "Nothing is committed", "same conversation"} {
		if !strings.Contains(view, want) {
			t.Errorf("pane lacks %q:\n%s", want, view)
		}
	}
	r.press(t, "y")
	if want := []string{"par %3 300"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops %v, want %v", r.h.stopCalls, want)
	}
	if got := git(t, r.repo, "rev-parse", "HEAD"); got != head {
		t.Error("the pause committed in the project folder")
	}
	if git(t, r.repo, "status", "--porcelain") == "" {
		t.Error("the project folder's own changes were touched")
	}
	if !p.Paused || p.ResumeID != "sess-P1" || p.ClaudeState != "paused" || p.Status == tree.StatusKilled {
		t.Fatalf("after the pause: paused %v resume %q state %q (notice %q)", p.Paused, p.ResumeID, p.ClaudeState, r.h.notice)
	}
	if !strings.Contains(r.h.notice, "Paused parent") || !strings.Contains(r.h.notice, "nothing was committed") {
		t.Errorf("notice %q", r.h.notice)
	}

	// w again: the same conversation in the same folder, with its own skip.
	drain(t, r.st, r.st.PauseOrResume())
	if len(r.h.resumes) != 1 {
		t.Fatalf("resumes %v, notice %q", r.h.resumes, r.h.notice)
	}
	if got := r.h.resumes[0]; got.ID != "sess-P1" || got.Dir != r.repo || got.Name != "par" || !got.Skip {
		t.Errorf("resume %+v, want sess-P1 in %s as par with skip", got, r.repo)
	}
	if p.Paused || p.Process.TmuxPane != "%77" || p.Process.TmuxPID != 7777 || p.Process.TmuxSession != "par" {
		t.Errorf("after the resume: %+v", p)
	}
	if p.AgentFlags != "--verbose" || p.AgentPermission != "acceptEdits" {
		t.Errorf("the record lost its flags or permission mode: %q %q", p.AgentFlags, p.AgentPermission)
	}
	if spec := r.h.notedSpecs[len(r.h.notedSpecs)-1]; spec.Flags != "--verbose" || spec.Permission != "acceptEdits" || !spec.Skip || spec.Dir != r.repo {
		t.Errorf("the resumed agent's record: %+v", spec)
	}
	if !strings.Contains(r.h.notice, "Resumed parent in") {
		t.Errorf("notice %q", r.h.notice)
	}
	// Neither the pause nor the resume touched the project folder's git.
	if got, st := git(t, r.repo, "rev-parse", "HEAD"), git(t, r.repo, "status", "--porcelain"); got != head || st != status {
		t.Errorf("the project folder changed: HEAD %s (was %s), status %q (was %q)", got, head, st, status)
	}
}

// Ship and fold stay worktree-only; w refuses a folder agent it can't confirm.
func TestAFolderAgentStillCantBeShippedAndIsPausedOnlyWhenConfirmed(t *testing.T) {
	r, p := folderRig(t)
	drain(t, r.st, r.st.BeginShip())
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "own worktree") {
		t.Errorf("P on a folder agent: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	r.h.sources["claude:P1"] = SideSource{Fork: "sess-P1", Folder: r.repo, ListedPane: "%9"} // another pane
	drain(t, r.st, r.st.PauseOrResume())
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "can't confirm") || p.Paused {
		t.Errorf("w on an unconfirmed folder agent: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	p.ClaudeCwd = ""
	drain(t, r.st, r.st.PauseOrResume())
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "which folder") {
		t.Errorf("w with no folder: notice %q", r.h.notice)
	}
}

// R right after Arbor was opened again: the agents a reboot stopped are not
// marked yet (that takes a few polls), so R used to say none was stopped. Now
// it says Arbor is still reading, and asks once the polls have told.
func TestRRightAfterARelaunchAsksOnceTheAgentsAreRead(t *testing.T) {
	st, h, n := restartedRig(t)
	h.polled = false                             // the first list has not been read yet
	if cmd := st.BeginRestoreAll(); cmd == nil { // its deadline (not run here: it waits 20 seconds)
		t.Error("the wait has no deadline of its own")
	}
	if strings.Contains(h.notice, "No agent was stopped") || !strings.Contains(h.notice, "still reading") || st.RestorePending() {
		t.Fatalf("R before the first list: notice %q, asked %v", h.notice, st.RestorePending())
	}
	polled(h)
	st.SyncClaudeNodes(time.Now()) // one poll: not marked yet
	if cmd := st.RestoreAfterLoad(false); cmd != nil || st.RestorePending() || !st.RestoreWaiting() {
		t.Fatalf("asked after one poll: %v", st.RestorePending())
	}
	if cmd := st.BeginRestoreAll(); cmd != nil || !strings.Contains(h.notice, "still reading") { // R again meanwhile: the same answer, no second deadline
		t.Errorf("notice %q, second deadline %v", h.notice, cmd != nil)
	}
	syncTimes(st, 2)
	if !n.StoppedByRestart {
		t.Fatalf("not marked after three polls: %+v", n)
	}
	drain(t, st, st.RestoreAfterLoad(false))
	if !st.RestorePending() || !strings.HasPrefix(st.RestorePrompt(), "Restore 1 agent? y/n (keen") || st.RestoreWaiting() {
		t.Fatalf("no question once the agents were read: %q (notice %q)", st.RestorePrompt(), h.notice)
	}
	drain(t, st, st.RestoreKey(keyOf("y")))
	if len(h.restores) != 1 || h.restores[0].ID != "conv-a" {
		t.Errorf("restores %+v", h.restores)
	}

	// Something has the keyboard when the list is read: no question opens
	// under the owner's hands; R again asks.
	st, h, _ = restartedRig(t)
	st.BeginRestoreAll()
	syncTimes(st, 3)
	if cmd := st.RestoreAfterLoad(true); cmd != nil || st.RestorePending() || !strings.Contains(h.notice, "press R again") {
		t.Errorf("busy: asked %v, notice %q", st.RestorePending(), h.notice)
	}
	drain(t, st, st.BeginRestoreAll())
	if !st.RestorePending() {
		t.Errorf("R after the list was read did not ask: %q", h.notice)
	}

	// An agent that is running is seen at the first poll: R does not wait.
	st, h, n = restartedRig(t)
	polled(h, listedOwn("keen", "conv-a", "S1", n.ClaudeCwd))
	h.running = map[int]string{100: "S1"}
	st.SyncClaudeNodes(time.Now())
	drain(t, st, st.BeginRestoreAll())
	if h.notice != "No agent was stopped by a restart" || st.RestoreWaiting() {
		t.Errorf("with every agent seen running: notice %q, waiting %v", h.notice, st.RestoreWaiting())
	}

	// It never waits for good: with no poll at all, its own deadline asks.
	restoreLoadWait = 10 * time.Millisecond
	t.Cleanup(func() { restoreLoadWait = 20 * time.Second })
	st, h, _ = restartedRig(t)
	h.polled = false
	deadline := st.BeginRestoreAll()
	if deadline == nil {
		t.Fatal("no deadline")
	}
	if _, ok := deadline().(RestoreWaitMsg); !ok {
		t.Fatal("the deadline's message is not RestoreWaitMsg")
	}
	drain(t, st, st.RestoreAfterLoad(false))
	if strings.Contains(h.notice, "still reading") || st.RestoreWaiting() {
		t.Errorf("past the wait: notice %q, waiting %v", h.notice, st.RestoreWaiting())
	}
}

// Review: a row of a process Arbor did not start, in the
// same conversation (claude --resume of it in a plain terminal, or in another
// pane), is never taken for the agent Arbor just started again: w, d, b, u
// and P keep to the row the owner picked.
func TestARowArborDidNotStartIsNeverTakenForTheAgentStartedAgain(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{ownRestartRow(r)}
	r.beginRestart(t)
	r.press(t, "y")
	gone := map[int]bool{}
	listedProcessGone = func(pid int) bool { return gone[pid] }
	t.Cleanup(func() {
		listedProcessGone = func(pid int) bool { return pid > 1 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }
	})
	for name, e := range map[string]AgentEntry{
		"a plain terminal": {Key: "claude:X2", Runtime: tree.RuntimeClaude, ID: "X2", Name: "own", State: "idle",
			Outside: true, PID: 5555, SessionID: "sess-C1", Cwd: r.cwt},
		"another pane of its session, no start record": {Key: "claude:X2", Runtime: tree.RuntimeClaude, ID: "X2", Name: "own", State: "idle",
			TmuxName: "add-b", Outside: true, PID: 5555, Pane: "%9", SessionID: "sess-C1", Cwd: r.cwt},
	} {
		polled(r.h, e)
		if got := r.st.StartedAgainNode("claude:X2"); got != "" {
			t.Errorf("%s: the row was taken for node %q", name, got)
		}
	}
	// The same row once its process has ended is the old listing of the agent
	// another Arbor window restarted (this window has no start record of the
	// new process): it stands for the agent. A plain terminal's never does.
	gone[5555] = true
	polled(r.h, AgentEntry{Key: "claude:X2", Runtime: tree.RuntimeClaude, ID: "X2", Name: "own", State: "idle",
		TmuxName: "add-b", Outside: true, PID: 5555, Pane: "%9", SessionID: "sess-C1", Cwd: r.cwt})
	if got := r.st.StartedAgainNode("claude:X2"); got != r.child.ID {
		t.Errorf("the ended old listing in its session finds node %q, want %q", got, r.child.ID)
	}
	polled(r.h, AgentEntry{Key: "claude:X2", Runtime: tree.RuntimeClaude, ID: "X2", Name: "own", State: "idle",
		Outside: true, PID: 5555, SessionID: "sess-C1", Cwd: r.cwt})
	if got := r.st.StartedAgainNode("claude:X2"); got != "" {
		t.Errorf("a plain terminal's ended listing was taken for node %q", got)
	}
	// A session of the conversation with a live process Arbor does not list
	// as its own is not the ended session either.
	polled(r.h)
	r.h.sessions = []claudecode.Session{{ID: "X2", SessionID: "sess-C1", Cwd: r.cwt, PID: 5555}}
	if got := r.st.StartedAgainNode("claude:X2"); got != "" {
		t.Errorf("a live session Arbor did not start was taken for node %q", got)
	}
}

// Review: with a project another window holds, that
// project's polls are skipped here, so it never looks read. R must not wait
// for it (it does not offer that project's agents anyway).
func TestRDoesNotWaitForAProjectAnotherWindowHolds(t *testing.T) {
	st, h, n := restartedRig(t)
	syncTimes(st, 3) // this project is read: keen is stopped by a restart
	if !n.StoppedByRestart {
		t.Fatalf("not marked: %+v", n)
	}
	other, oh, _ := restartedRig(t) // never synced here
	oh.bound = "px"
	h.engines = []*State{other}
	h.held = map[string]string{"px": "another Arbor window has it open"}
	st.BeginRestoreAll()
	if !st.RestorePending() || st.RestoreWaiting() {
		t.Fatalf("R waited for a held project: notice %q", h.notice)
	}
	if !strings.HasPrefix(st.RestorePrompt(), "Restore 1 agent? y/n (keen") {
		t.Errorf("prompt %q", st.RestorePrompt())
	}
}

// Esc drops an R that waits: no question comes up when the agents are read.
func TestEscDropsAWaitingR(t *testing.T) {
	st, h, _ := restartedRig(t)
	st.BeginRestoreAll()
	if !st.RestoreWaiting() {
		t.Fatalf("R did not wait: %q", h.notice)
	}
	if !st.CancelRestoreWait() || st.RestoreWaiting() {
		t.Fatal("the wait was not dropped")
	}
	syncTimes(st, 3)
	if cmd := st.RestoreAfterLoad(false); cmd != nil || st.RestorePending() {
		t.Errorf("a dropped R asked anyway: %q", st.RestorePrompt())
	}
}

// Regression: a claude --resume of a folder agent's conversation
// in another tmux session, right after its :restart. The hand copy is listed
// apart from the agent (agentsview GiveIDs gives it its own id), it is not
// Arbor's to stop, and the agent Arbor started stays pausable.
func TestAHandCopyOfAnAgentsConversationLeavesTheAgentPausable(t *testing.T) {
	r, p := folderRig(t)
	own := AgentEntry{Key: "claude:P1", Runtime: tree.RuntimeClaude, ID: "P1", Name: "parent", State: "idle", TmuxName: "par",
		PID: 300, Pane: "%3", SessionID: "sess-P1", Cwd: r.repo, StartedHere: true, StartedPane: "%3", StartedPID: 300, StartedDir: r.repo}
	copyOf := AgentEntry{Key: "claude:P1-pid9", Runtime: tree.RuntimeClaude, ID: "P1-pid9", Name: "parent", State: "idle", TmuxName: "plain",
		PID: 9, Pane: "%9", SessionID: "sess-P1", Cwd: r.repo}
	polled(r.h, own, copyOf)
	syncTimes(r.st, 2)
	if p.ClaudeID != "P1" || p.ClaudeCwd != r.repo || p.Process.TmuxPane != "%3" || p.Outside {
		t.Fatalf("the agent's record moved to the hand copy: %+v", p)
	}
	var copyNode *tree.Node
	for _, n := range r.h.tree.State().Nodes {
		if n.ClaudeID == "P1-pid9" {
			copyNode = n
		}
	}
	if copyNode == nil || copyNode.ID == p.ID {
		t.Fatalf("the hand copy has no row of its own: %+v", copyNode)
	}
	r.h.cursor = p.ID
	drain(t, r.st, r.st.PauseOrResume())
	if !r.st.AgentFoldOpen() || r.st.fold.Mode != modePause {
		t.Fatalf("the agent Arbor started can't be paused while a hand copy runs: %q", r.h.notice)
	}
	r.press(t, "n")
	r.h.cursor = copyNode.ID
	drain(t, r.st, r.st.PauseOrResume())
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "didn't start this agent") {
		t.Errorf("w on the hand copy: open %v, notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}
