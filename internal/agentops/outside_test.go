package agentops

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// These tests are about the Claude sessions Arbor did not start: the poll
// says which process each one is, and the tree keeps one node per process,
// following it through /clear and /resume.

const (
	startA = "Fri Nov 13 04:21:51 2026"
	startB = "Fri Nov 13 05:00:00 2026"
)

// outsideEntry is what the Agents view serves for a session Arbor did not start.
func outsideEntry(sid string, pid int, start, cwd, state string) AgentEntry {
	return AgentEntry{
		Key: "claude:term-" + sid, Runtime: tree.RuntimeClaude, ID: "term-" + sid, Name: "proj", State: state, TmuxName: "proj",
		Outside: true, PID: pid, ProcStart: start, SessionID: sid, Cwd: cwd, Pane: "%35", PanePID: 900, TmuxSession: "proj",
	}
}

func outsideNodes(h *fakeHost) []*tree.Node {
	var out []*tree.Node
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.Outside {
			out = append(out, n)
		}
	}
	return out
}

func TestAnOutsideSessionBecomesAFullAgentNodeRecordingWhoItIs(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())

	nodes := outsideNodes(h)
	if len(nodes) != 1 {
		t.Fatalf("outside nodes = %d, want 1", len(nodes))
	}
	n := nodes[0]
	if n.Type != tree.NodeAgent || n.ParentID != tree.RootID || n.ClaudeID != "term-sid-1" || n.ResumeID != "sid-1" {
		t.Errorf("node = %+v", n)
	}
	info, ok := n.BranchInfo()
	if !ok || !info.Outside || info.Worktree != "" || info.Branch != "" || info.Kind != tree.KindOutsideAgent {
		t.Errorf("BranchInfo = %+v %v: an outside agent has no worktree or branch", info, ok)
	}
	if info.ClaudePID != 4242 || info.ClaudeStart != startA || info.ClaudeCwd != "/work/repo" {
		t.Errorf("who it is: %+v", info)
	}
	if info.Session != "proj" || info.Pane != "%35" || info.PID != 900 || info.ResumeID != "sid-1" {
		t.Errorf("the identity: %+v", info)
	}
	if n.Kept {
		t.Error("a found session is a mirror, not a kept link")
	}
	// A plain agent node still has no BranchInfo.
	if _, ok := (&tree.Node{Type: tree.NodeAgent}).BranchInfo(); ok {
		t.Error("a node with no worktree and not outside must have no BranchInfo")
	}
}

func TestAnOutsideAgentKeepsItsNodeWhenTheConversationChanges(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	node := outsideNodes(h)[0]

	// /clear: the same process now has another conversation
	polled(h, outsideEntry("sid-2", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())

	nodes := outsideNodes(h)
	if len(nodes) != 1 || nodes[0].ID != node.ID {
		t.Fatalf("the node must be updated in place, got %d outside nodes", len(nodes))
	}
	if node.ClaudeID != "term-sid-2" || node.ResumeID != "sid-2" || node.LiveKey != "claude:term-sid-2" {
		t.Errorf("node after /clear = %+v", node)
	}
	// the old conversation is shown as ended, resumable
	var old *tree.Node
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ResumeID == "sid-1" {
			old = n
		}
	}
	if old == nil || old.Status != tree.StatusKilled || !old.Kept || old.ClaudeCwd != "/work/repo" || old.Outside {
		t.Fatalf("the old conversation = %+v", old)
	}
	// another poll adds nothing
	st.SyncClaudeNodes(time.Now())
	if len(h.tree.Children(tree.RootID)) != 2 {
		t.Errorf("root children = %d, want the agent and the ended line", len(h.tree.Children(tree.RootID)))
	}
}

func TestTheOldConversationIsNotShownEndedWhileALiveCardClaimsIt(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	// another live session (another process) is in sid-1 now, after /resume elsewhere
	h.sessions = []claudecode.Session{{ID: "term-sid-1", SessionID: "sid-1", PID: 5151, Kind: claudecode.KindInteractive}}
	polled(h, outsideEntry("sid-2", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ResumeID == "sid-1" {
			t.Fatalf("sid-1 is claimed by a live card, so no ended line for it: %+v", n)
		}
	}
}

func TestAnOutsideAgentFollowsItsFolder(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	node := outsideNodes(h)[0]
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo/sub", "working"))
	st.SyncClaudeNodes(time.Now())
	if node.ClaudeCwd != "/work/repo/sub" || node.ClaudeState != "working" || len(outsideNodes(h)) != 1 {
		t.Errorf("node = cwd %q state %q (%d outside nodes)", node.ClaudeCwd, node.ClaudeState, len(outsideNodes(h)))
	}
}

func TestOneProcessNeverHasTwoNodes(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	first := outsideNodes(h)[0]
	// a second node claiming the same live process (a stale copy)
	dup, err := h.tree.AddAgentNode(tree.RootID, "copy", tree.NodeAgent, "claude:term-other")
	if err != nil {
		t.Fatal(err)
	}
	dup.ClaudeID, dup.Outside, dup.Process.ClaudePID, dup.Process.ClaudeStart, dup.AgentRuntime = "term-other", true, 4242, startA, tree.RuntimeClaude
	st.SyncClaudeNodes(time.Now())
	nodes := outsideNodes(h)
	if len(nodes) != 1 || nodes[0].ID != first.ID {
		t.Fatalf("outside nodes after the duplicate = %d, want only the one the poll lists", len(nodes))
	}
	if h.tree.Get(dup.ID) != nil && h.tree.Get(dup.ID).Outside {
		t.Error("the duplicate still claims the process")
	}
}

func TestANewProcessInTheSamePaneIsANewNode(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	first := outsideNodes(h)[0]
	// the user quit Claude and started another in the same pane: other pid and start time
	polled(h, outsideEntry("sid-9", 5000, startB, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	var second *tree.Node
	for _, n := range outsideNodes(h) {
		if n.Process.ClaudePID == 5000 {
			second = n
		}
	}
	if second == nil || second.ID == first.ID || second.ResumeID != "sid-9" {
		t.Fatalf("the new process must get its own node: %+v", second)
	}
	if first.Process.ClaudePID != 4242 {
		t.Errorf("the old node must not be re-pointed at the new process: %+v", first)
	}
}

func TestAnOutsideAgentWhoseFolderLeftTheProjectLeavesTheTree(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	node := outsideNodes(h)[0]
	// /resume of a session from another folder moved the process there: the project's list no longer has it,
	// but the process is still listed (in another project)
	h.sessions = []claudecode.Session{{ID: "term-sid-7", SessionID: "sid-7", PID: 4242, Kind: claudecode.KindInteractive, Cwd: "/elsewhere"}}
	polled(h)
	for i := 0; i < 5; i++ {
		st.SyncClaudeNodes(time.Now())
	}
	if n := h.tree.Get(node.ID); n != nil && n.Status != tree.StatusKilled {
		t.Errorf("the node must leave the project, got %+v", n)
	}
}

func TestAnOutsideNodeWithAnAgentUnderItIsSavedAndLoadedBack(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	node := outsideNodes(h)[0]
	startedNode(t, h, node.ID, "arbor-branch", "sess-b", "arbor-branch", "")
	path := filepath.Join(t.TempDir(), "session.json")
	if err := tree.Save(path, h.tree.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := tree.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.Nodes[node.ID]
	if got == nil || !got.Outside || got.Process.ClaudePID != 4242 || got.Process.ClaudeStart != startA || got.ClaudeCwd != "/work/repo" || got.ResumeID != "sid-1" {
		t.Fatalf("loaded = %+v", got)
	}
}

// ---- u, P ----

func TestUAndPOnAnAdoptedNodeSayOneLine(t *testing.T) {
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	node := outsideNodes(h)[0]
	h.cursor = node.ID
	const want = "started outside Arbor: branch it with b, then fold or ship the branch"
	for name, press := range map[string]func(){
		"u": func() { startFoldAnswered(t, st) },
		"P": func() { drain(t, st, st.BeginShip()) },
	} {
		h.notice = ""
		press()
		if h.notice != want {
			t.Errorf("%s said %q, want %q", name, h.notice, want)
		}
		if st.AgentFoldOpen() {
			t.Errorf("%s opened a pane", name)
		}
	}
}

// ---- w ----

func adopted(t *testing.T) (*State, *fakeHost, *tree.Node) {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	polled(h, outsideEntry("sid-1", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	node := outsideNodes(h)[0]
	h.cursor = node.ID
	return st, h, node
}

func TestWAsksWithTheStrongerWordsAndStopsOnlyOnY(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.PauseOrResume())
	if !st.StopPending() {
		t.Fatalf("no question; notice %q", h.notice)
	}
	prompt := st.StopPrompt()
	if !strings.Contains(prompt, "started outside Arbor; stop it? you can resume it from Arbor") || !strings.HasSuffix(prompt, "y/n") {
		t.Errorf("prompt = %q", prompt)
	}
	// anything but y: nothing is stopped
	drain(t, st, st.StopKey(keyOf("n")))
	if len(h.outsideStops) != 0 || st.StopPending() || h.notice != "Not stopped" || !node.Outside {
		t.Fatalf("n stopped something: stops %v notice %q", h.outsideStops, h.notice)
	}
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("enter")))
	if len(h.outsideStops) != 0 {
		t.Fatalf("enter must not count as y: %v", h.outsideStops)
	}
	// y: SIGTERM to the recorded process (with its start time), never the pane
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	if len(h.outsideStops) != 1 || h.outsideStops[0].PID != 4242 || h.outsideStops[0].Start != startA {
		t.Fatalf("stops = %v", h.outsideStops)
	}
	if len(h.stopCalls) != 0 {
		t.Fatalf("the tmux pane stop (kill-pane) must never be used on an adopted agent: %v", h.stopCalls)
	}
	if node.Outside || !node.Paused || node.ResumeID != "sid-1" || node.Process.ClaudePID != 0 || !node.Kept {
		t.Errorf("node after the stop = %+v", node)
	}
	if node.AskedName != "proj" { // the tmux session it ran in
		t.Errorf("asked name after the stop = %q, want proj", node.AskedName)
	}
	if !strings.Contains(h.notice, "only its Claude process ended") {
		t.Errorf("notice = %q", h.notice)
	}
}

func TestWOnABusyAdoptedAgentSaysSo(t *testing.T) {
	st, h, node := adopted(t)
	_ = h.tree.SetClaudeState(node.ID, "working", tree.StatusRunning)
	drain(t, st, st.PauseOrResume())
	if !strings.Contains(st.StopPrompt(), "in the middle of a turn") {
		t.Errorf("prompt = %q", st.StopPrompt())
	}
}

func TestAStopThatIsRefusedLeavesTheNodeAlone(t *testing.T) {
	st, h, node := adopted(t)
	h.outsideStopErr = errors.New("that process is not the one Arbor recorded")
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	if !node.Outside || node.Paused || !strings.Contains(h.notice, "Not stopped") {
		t.Errorf("node = %+v, notice %q", node, h.notice)
	}
}

func TestResumeRestartsAStoppedAdoptedAgentArborsWay(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	h.ws = newWorkspace(t)
	drain(t, st, st.PauseOrResume())
	if len(h.resumes) != 1 || h.resumes[0].ID != "sid-1" || h.resumes[0].Dir != "/work/repo" || h.resumes[0].Runtime != tree.RuntimeClaude {
		t.Fatalf("resumes = %+v", h.resumes)
	}
	if node.Paused || node.Process.TmuxSession == "" || node.Process.TmuxPane != "%77" || node.Process.TmuxPID != 7777 || node.LiveKey != "tmux:"+node.Process.TmuxSession || node.Outside {
		t.Errorf("node after resume = %+v", node)
	}
	// an Arbor-started agent is never re-marked outside, even though the poll lists a live card for it
	polled(h, AgentEntry{Key: "claude:term-sid-1b", Runtime: tree.RuntimeClaude, ID: "term-sid-1b", Name: node.Process.TmuxSession, State: "idle", TmuxName: node.Process.TmuxSession,
		Outside: true, PID: 6000, ProcStart: startB, SessionID: "sid-1", Cwd: "/work/repo", Pane: "%77", PanePID: 7777, TmuxSession: node.Process.TmuxSession})
	st.SyncClaudeNodes(time.Now())
	if node.Outside {
		t.Error("an agent Arbor resumed must not become an outside agent again")
	}
}

// An agent Arbor did not start is resumed with the permission prompts on,
// whatever any record says (found in review).
func TestAResumedAdoptedAgentNeverSkips(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	node.SkipPermissions = true // even a stray flag on its node
	h.ws = newWorkspace(t)
	drain(t, st, st.PauseOrResume())
	if len(h.resumes) != 1 || h.resumes[0].Skip {
		t.Fatalf("resumes = %+v", h.resumes)
	}
}

// w on a stopped adopted agent: the node is saved before the list shows the
// agent again, and the Agents view is told Arbor started it.
func TestAResumedAdoptedAgentIsSavedAndNoted(t *testing.T) {
	st, h, node := adopted(t)
	drain(t, st, st.PauseOrResume())
	drain(t, st, st.StopKey(keyOf("y")))
	h.ws = newWorkspace(t) // the resume needs a project
	drain(t, st, st.PauseOrResume())
	if len(h.resumes) != 1 {
		t.Fatalf("resumes = %+v (notice %q)", h.resumes, h.notice)
	}
	got := savedAgain(t, h).Nodes[node.ID]
	if got == nil || got.Process.TmuxSession == "" || got.Process.TmuxPID != 7777 || got.ResumeID != "sid-1" || got.Outside {
		t.Fatalf("saved node = %+v", got)
	}
	if len(h.noted) != 1 || h.noted[0].Pane.First.PID != 7777 {
		t.Errorf("the Agents view was told %+v", h.noted)
	}
}

func TestAnEndedEarlierConversationCanBeResumed(t *testing.T) {
	st, h, _ := adopted(t)
	polled(h, outsideEntry("sid-2", 4242, startA, "/work/repo", "idle"))
	st.SyncClaudeNodes(time.Now())
	var old *tree.Node
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ResumeID == "sid-1" {
			old = n
		}
	}
	if old == nil {
		t.Fatal("no ended line for the earlier conversation")
	}
	h.ws = newWorkspace(t)
	h.cursor = old.ID
	drain(t, st, st.PauseOrResume())
	if len(h.resumes) != 1 || h.resumes[0].ID != "sid-1" {
		t.Fatalf("resumes = %+v (notice %q)", h.resumes, h.notice)
	}
	if old.Status == tree.StatusKilled || old.Paused {
		t.Errorf("the resumed conversation is alive again: %+v", old)
	}
}

func newWorkspace(t *testing.T) *workspace.Workspace {
	t.Helper()
	return workspace.Open(t.TempDir())
}
