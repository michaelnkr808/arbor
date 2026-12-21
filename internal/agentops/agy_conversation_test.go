package agentops

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agycli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	agyConv  = "c6dc6887-6a6e-423a-8889-ad004a08a56c"
	agyOther = "75028604-f1ac-417d-aaac-d8545d3e6d62"
)

var agyRuntime = programs.ByID(programs.IDAntigravity).Runtime

// agyHome gives the test a home folder of its own, where Antigravity keeps
// its files.
func agyHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	agy := filepath.Join(home, ".gemini", "antigravity-cli")
	agyRunning = nil
	was := agyProcesses
	agyProcesses = func() ([]agycli.Proc, error) {
		var out []agycli.Proc
		for _, p := range agyRunning {
			p.Open = nil
			for _, id := range p.held {
				p.Open = append(p.Open, filepath.Join(agy, "conversations", id+".db"))
			}
			out = append(out, p.Proc)
		}
		return out, nil
	}
	t.Cleanup(func() { agyProcesses, agyRunning = was, nil })
	return agy
}

// agyProc is a running Antigravity process of a test and the conversations
// whose files it holds open.
type agyProc struct {
	agycli.Proc
	held []string
}

// agyRunning are the Antigravity processes the tests' agyProcesses lists.
var agyRunning []*agyProc

// agyAgentHolds makes the rig's agent (its pane's process, 4242) hold
// conversation id's file open.
func agyAgentHolds(id string) {
	for _, p := range agyRunning {
		if p.PID == 4242 {
			p.held = append(p.held, id)
			return
		}
	}
	agyRunning = append(agyRunning, &agyProc{Proc: agycli.Proc{PID: 4242, PPID: 1}, held: []string{id}})
}

func agyWrite(t *testing.T, path, body string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// agyRan writes what Antigravity keeps when the agent's own conversation id
// ran in folder dir that long after the sessions began: its list of each
// folder's last conversation and the conversation's own file, which the
// agent's process holds open.
func agyRan(t *testing.T, agy, dir, id string, after time.Duration) {
	t.Helper()
	agyAgentHolds(id)
	agyWrote(t, agy, dir, id, after)
}

// agyWrote writes the list entry and the file of conversation id in dir as
// agyRan does, for a conversation the agent's process does not hold.
func agyWrote(t *testing.T, agy, dir, id string, after time.Duration) {
	t.Helper()
	at := sessionBegan.Add(after)
	agyWrite(t, filepath.Join(agy, "cache", "last_conversations.json"), `{"`+dir+`": "`+id+`"}`, at)
	agyWrite(t, filepath.Join(agy, "conversations", id+".db"), "", at)
}

func agyChild(r *foldRig) {
	r.child.AgentRuntime = agyRuntime
	r.child.ClaudeID, r.child.LiveKey = "add-b", "agy:add-b"
	r.h.sources = map[string]SideSource{"agy:add-b": {Folder: r.cwt, ListedPane: "%5"}}
}

func agyListed(name, dir string) AgentEntry {
	return AgentEntry{Key: "agy:" + name, Runtime: agyRuntime, ID: name, Name: name, State: "idle", TmuxName: name, Worktree: dir, SessionBegan: sessionBegan}
}

func agyRestartRow(r *foldRig) RestartRow {
	return RestartRow{Key: "agy:add-b", Name: "add-b", Project: "Proj", Runtime: agyRuntime, State: "idle",
		ListID: "add-b", Cwd: r.cwt, TmuxName: "add-b", Pane: "%5"}
}

const agySharedWords = "Arbor can't yet tell which Antigravity conversation is this agent's when the folder is shared"

func TestAnAntigravityAgentInItsOwnWorktreeLearnsTheConversationAntigravityNamesForIt(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	agyRan(t, agy, r.cwt, agyOther, -time.Minute)
	polled(r.h, agyListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	if r.child.ResumeID != "" {
		t.Fatalf("learned %q from an entry written before the agent started", r.child.ResumeID)
	}
	agyRan(t, agy, r.cwt, agyConv, time.Minute)
	syncTimes(r.st, 1)
	if r.child.ResumeID != agyConv {
		t.Fatalf("conversation %q, want %s", r.child.ResumeID, agyConv)
	}
	if id, why := r.st.conversationNow(r.child); id != agyConv || why != "" {
		t.Errorf("at a use: %q %q", id, why)
	}
	agyRan(t, agy, r.cwt, agyOther, 2*time.Minute)
	syncTimes(r.st, 1)
	if r.child.ResumeID != agyConv {
		t.Errorf("a later conversation in the folder replaced the learned one: %q", r.child.ResumeID)
	}
	if id, why := r.st.conversationNow(r.child); id != "" || !strings.HasPrefix(why, "Arbor can no longer tell which Antigravity conversation is this agent's") {
		t.Errorf("at a use after another ran there: %q %q", id, why)
	}
}

func TestWPausesAndResumesAnAntigravityAgentInTheSameConversation(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	agyRan(t, agy, r.cwt, agyConv, time.Minute)
	polled(r.h, agyListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	r.paused(t)
	if n := r.h.tree.Get(r.child.ID); n.ResumeID != agyConv {
		t.Fatalf("paused with conversation %q", n.ResumeID)
	}
	r.pause(t)
	if want := []resumeCall{{agyRuntime, agyConv, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
}

func TestRestartRestartsAnAntigravityAgentInItsOwnConversation(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	agyRan(t, agy, r.cwt, agyConv, time.Minute)
	r.child.ResumeID = agyConv
	r.h.restartRows = []RestartRow{agyRestartRow(r)}
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 1 {
		t.Fatalf("items %v skipped %v", r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	if want := []string{"add-b %5 4242"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops %v, want %v", r.h.stopCalls, want)
	}
	if want := []resumeCall{{agyRuntime, agyConv, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused || n.ResumeID != agyConv {
		t.Errorf("record after the restart %+v", n)
	}
}

func TestRestartRefusesAnAntigravityAgentWhoseConversationIsUnknown(t *testing.T) {
	agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	run := r.st.planRestart([]RestartRow{agyRestartRow(r)})
	if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, "Arbor doesn't know which Antigravity conversation it is in") {
		t.Errorf("items %v skipped %v", run.Items, run.Skipped)
	}
	r.child.ResumeID = agyConv
	run = r.st.planRestart([]RestartRow{agyRestartRow(r)})
	if len(run.Items) != 0 || len(run.Skipped) != 1 || run.Skipped[0].Why != "Arbor can't find Antigravity's conversation "+agyConv+" in this agent's folder, so it will not resume it" {
		t.Errorf("a conversation Antigravity no longer keeps: items %v skipped %v", run.Items, run.Skipped)
	}
	if len(r.h.stopCalls) != 0 {
		t.Errorf("stopped %v", r.h.stopCalls)
	}
}

func TestAnAntigravityAgentStoppedByARestartIsBroughtBackWithItsModel(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	agyRan(t, agy, r.cwt, agyConv, time.Minute)
	r.child.ResumeID, r.child.AgentModel, r.child.SkipPermissions = agyConv, "gemini-4-hydrogen-low", true
	r.h.running = map[int]string{}
	polled(r.h)
	syncTimes(r.st, 3)
	n := r.h.tree.Get(r.child.ID)
	if !n.StoppedByRestart || n.Status == tree.StatusKilled {
		t.Fatalf("record %+v", n)
	}
	if why := BringBackRefusal(n); why != "" {
		t.Fatalf("R refuses: %q", why)
	}
	it, why := r.st.restoreItemFor(n)
	if why != "" || it.Spec.Runtime != agyRuntime || it.Spec.ID != agyConv || it.Spec.Dir != r.cwt || it.Spec.Model != "gemini-4-hydrogen-low" || !it.Spec.Skip {
		t.Errorf("restore %q %+v", why, it.Spec)
	}
}

func TestAnAntigravityAgentInTheProjectFolderIsRefusedWithTheReason(t *testing.T) {
	agy := agyHome(t)
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	n := ownAgent(t, h, "keen", "keen", "/tmp/proj")
	n.AgentRuntime, n.LiveKey = agyRuntime, "agy:keen"
	agyRan(t, agy, "/tmp/proj", agyConv, time.Minute)
	if _, why := st.planPause(n, false); why != agySharedWords {
		t.Errorf("w: %q", why)
	}
	run := st.planRestart([]RestartRow{{Key: "agy:keen", Name: "keen", Runtime: agyRuntime, State: "idle", ListID: "keen", Cwd: "/tmp/proj", TmuxName: "keen", Pane: "%1"}})
	if len(run.Skipped) != 1 || run.Skipped[0].Why != agySharedWords {
		t.Errorf(":restart: %v", run.Skipped)
	}
	n.ResumeID, n.StoppedByRestart = agyConv, true
	if why := BringBackRefusal(n); why != "keen: "+agySharedWords {
		t.Errorf("R: %q", why)
	}
	if restartCandidate(n) {
		t.Error("an Antigravity agent in the project folder is offered to R")
	}
}

func TestTwoAntigravityAgentsInOneWorktreeNeverLearnAConversation(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	other, err := r.h.tree.AddAgentNode(tree.RootID, "other", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	other.Kept, other.AgentRuntime, other.ClaudeID, other.LiveKey = true, agyRuntime, "other", "agy:other"
	other.WorktreePath = r.cwt
	tracking.WriteProcess(other, tracking.Written{Pane: tracking.Pane{Session: "other", ID: "%6", First: tracking.Proc{PID: 4343, Start: "S4343"}}, At: time.Now()})
	agyRan(t, agy, r.cwt, agyConv, time.Minute)
	polled(r.h, agyListed("add-b", r.cwt), agyListed("other", r.cwt))
	syncTimes(r.st, 2)
	if r.child.ResumeID != "" || other.ResumeID != "" {
		t.Fatalf("learned %q and %q in a shared folder", r.child.ResumeID, other.ResumeID)
	}
}

func TestAConversationRunByHandInTheWorktreeIsNeverLearnedAsTheAgents(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	hand := &agyProc{Proc: agycli.Proc{PID: 9001, PPID: 1, Cwd: r.cwt}, held: []string{agyOther}}
	agyRunning = append(agyRunning, hand)
	agyWrote(t, agy, r.cwt, agyOther, time.Minute)
	polled(r.h, agyListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	if r.child.ResumeID != "" {
		t.Fatalf("learned %q while a hand-run Antigravity works in the worktree", r.child.ResumeID)
	}
	agyRunning = slicesWithout(agyRunning, hand)
	syncTimes(r.st, 1)
	if r.child.ResumeID != "" {
		t.Fatalf("learned the hand-run conversation %q after it quit", r.child.ResumeID)
	}
	r.pause(t)
	if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, "Arbor doesn't know which Antigravity conversation it is in") {
		t.Errorf("w: stops %v resumes %v notice %q", r.h.stopCalls, r.h.resumes, r.h.notice)
	}
	agyAgentHolds(agyConv)
	agyRunning = append(agyRunning, hand)
	agyWrote(t, agy, r.cwt, agyConv, 2*time.Minute)
	syncTimes(r.st, 1)
	if r.child.ResumeID != "" {
		t.Errorf("learned %q while another Antigravity works in the worktree", r.child.ResumeID)
	}
}

func TestNothingIsLearnedWhenTheProcessesCantBeRead(t *testing.T) {
	agy := agyHome(t)
	r := newFoldRig(t, true)
	agyChild(r)
	agyRan(t, agy, r.cwt, agyConv, time.Minute)
	agyProcesses = func() ([]agycli.Proc, error) { return nil, os.ErrDeadlineExceeded }
	polled(r.h, agyListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	if r.child.ResumeID != "" {
		t.Errorf("learned %q with no list of processes", r.child.ResumeID)
	}
}

func slicesWithout(ps []*agyProc, p *agyProc) []*agyProc {
	var out []*agyProc
	for _, q := range ps {
		if q != p {
			out = append(out, q)
		}
	}
	return out
}

func TestTheProcessesAreReadOnlyWhenTheWorktreeHasAFreshEntry(t *testing.T) {
	agy := agyHome(t)
	reads := 0
	listed := agyProcesses
	agyProcesses = func() ([]agycli.Proc, error) {
		reads++
		return listed()
	}
	r := newFoldRig(t, true)
	agyChild(r)
	polled(r.h, agyListed("add-b", r.cwt))
	syncTimes(r.st, 3)
	if reads != 0 {
		t.Errorf("%d reads with no entry for the worktree", reads)
	}
	agyAgentHolds(agyConv)
	agyWrote(t, agy, r.cwt, agyConv, -time.Minute)
	syncTimes(r.st, 3)
	if reads != 0 || r.child.ResumeID != "" {
		t.Errorf("%d reads, conversation %q, with only an entry from before the agent started", reads, r.child.ResumeID)
	}
	agyWrote(t, agy, r.cwt, agyConv, 2*time.Minute)
	syncTimes(r.st, 1)
	if reads != 1 || r.child.ResumeID != agyConv {
		t.Errorf("%d reads, conversation %q, with a fresh entry", reads, r.child.ResumeID)
	}
	syncTimes(r.st, 3)
	if reads != 1 {
		t.Errorf("%d reads once learned", reads)
	}
}
