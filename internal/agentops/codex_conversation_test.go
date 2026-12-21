package agentops

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/codexcli"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const sharedFolderWords = "Arbor can't yet tell which Codex conversation is this agent's when the folder is shared"

// codexChild makes the rig's child a Codex agent in its own worktree, as a
// worktree start records it.
func codexChild(r *foldRig) {
	r.child.AgentRuntime = tree.RuntimeCodex
	r.child.ClaudeID, r.child.LiveKey = "add-b", "codex:add-b"
	r.h.sources = map[string]SideSource{"codex:add-b": {Folder: r.cwt, ListedPane: "%5"}}
}

// sessionBegan is when the listed Codex agents' tmux sessions began.
var sessionBegan = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// codexListed is the Agents view's entry of a Codex agent in folder dir.
func codexListed(name, dir string) AgentEntry {
	return AgentEntry{Key: "codex:" + name, Runtime: tree.RuntimeCodex, ID: name, Name: name, State: "idle", TmuxName: name, Worktree: dir, SessionBegan: sessionBegan}
}

// codexHome gives the test Codex's own folder of its own (CODEX_HOME).
func codexHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	return home
}

// codexThread writes Codex's file of a terminal conversation id that began in
// dir that long after the sessions did.
func codexThread(t *testing.T, home, id, dir string, after time.Duration) {
	t.Helper()
	at := sessionBegan.Add(after)
	day := filepath.Join(home, "sessions", at.Format("2006"), at.Format("01"), at.Format("02"))
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"session_meta","payload":{"id":"` + id + `","cwd":"` + dir + `","originator":"codex-tui","source":"cli","timestamp":"` + at.Format(time.RFC3339Nano) + `"}}` + "\n"
	if err := os.WriteFile(filepath.Join(day, "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

const noLongerTells = "Arbor can no longer tell which Codex conversation is this agent's"

func TestACodexAgentInItsOwnWorktreeLearnsItsOneConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "before", r.cwt, -time.Minute)
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	if r.child.ResumeID != "" {
		t.Fatalf("learned %q before Codex wrote any conversation", r.child.ResumeID)
	}
	codexThread(t, home, "t-1", r.cwt, 5*time.Minute)
	syncTimes(r.st, 1)
	if r.child.ResumeID != "t-1" {
		t.Fatalf("conversation %q, want t-1", r.child.ResumeID)
	}
	if id, why := r.st.conversationNow(r.child); id != "t-1" || why != "" {
		t.Errorf("at a use: %q %q", id, why)
	}
	codexThread(t, home, "t-2", r.cwt, 7*time.Minute)
	syncTimes(r.st, 1)
	if r.child.ResumeID != "t-1" {
		t.Errorf("a later conversation in the folder replaced the learned one: %q", r.child.ResumeID)
	}
	if id, why := r.st.conversationNow(r.child); id != "" || !strings.HasPrefix(why, noLongerTells) {
		t.Errorf("at a use after another began: %q %q", id, why)
	}
}

func TestTwoConversationsInTheWorktreeAreNeverGuessed(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	codexThread(t, home, "t-2", r.cwt, 2*time.Minute)
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	if r.child.ResumeID != "" {
		t.Fatalf("guessed %q", r.child.ResumeID)
	}
	r.pause(t)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "more than one Codex conversation ran in its worktree") {
		t.Errorf("w: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	if len(r.h.stopCalls) != 0 {
		t.Errorf("stopped %v", r.h.stopCalls)
	}
}

func TestTwoCodexAgentsInOneFolderNeverGetEachOthersConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	other, err := r.h.tree.AddAgentNode(tree.RootID, "other", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	other.Kept, other.AgentRuntime, other.ClaudeID, other.LiveKey = true, tree.RuntimeCodex, "other", "codex:other"
	other.WorktreePath = r.cwt
	tracking.WriteProcess(other, tracking.Written{Pane: tracking.Pane{Session: "other", ID: "%6", First: tracking.Proc{PID: 4343, Start: "S4343"}}, At: time.Now()})
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	polled(r.h, codexListed("add-b", r.cwt), codexListed("other", r.cwt))
	syncTimes(r.st, 2)
	if r.child.ResumeID != "" || other.ResumeID != "" {
		t.Fatalf("learned %q and %q in a shared folder", r.child.ResumeID, other.ResumeID)
	}
	if _, why := r.st.conversationOf(r.child); why == "" {
		t.Error("a conversation was named for an agent in a shared folder")
	}
}

func TestWPausesAndResumesACodexAgentInItsLearnedConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	r.paused(t)
	if n := r.h.tree.Get(r.child.ID); n.ResumeID != "t-1" {
		t.Fatalf("paused with conversation %q", n.ResumeID)
	}
	r.pause(t)
	if want := []resumeCall{{tree.RuntimeCodex, "t-1", r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
}

func TestAPausedCodexRecordWithNoConversationIsRefusedHonestly(t *testing.T) {
	r := newFoldRig(t, true)
	codexChild(r)
	r.child.Paused = true
	r.pause(t)
	if len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, "Arbor doesn't know which Codex conversation it is in") ||
		!strings.Contains(r.h.notice, "an older Arbor made its record") {
		t.Errorf("resumes %v notice %q", r.h.resumes, r.h.notice)
	}
}

func codexRestartRow(r *foldRig) RestartRow {
	return RestartRow{Key: "codex:add-b", Name: "add-b", Project: "Proj", Runtime: tree.RuntimeCodex, State: "idle",
		ListID: "add-b", Cwd: r.cwt, TmuxName: "add-b", Pane: "%5"}
}

func TestRestartRestartsACodexAgentInItsOwnConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	r.child.ResumeID = "t-1"
	r.h.restartRows = []RestartRow{codexRestartRow(r)}
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 1 {
		t.Fatalf("items %v skipped %v", r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	if want := []string{"add-b %5 4242"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops %v, want %v", r.h.stopCalls, want)
	}
	if want := []resumeCall{{tree.RuntimeCodex, "t-1", r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
	n := r.h.tree.Get(r.child.ID)
	if n.Paused || n.ResumeID != "t-1" || n.LiveKey != "codex:add-b" || n.Process.TmuxPane != "%77" {
		t.Errorf("record after the restart %+v", n)
	}
	if len(r.h.notedSpecs) != 1 || r.h.notedSpecs[0].Runtime != tree.RuntimeCodex {
		t.Errorf("noted %+v", r.h.notedSpecs)
	}
}

func TestRestartRefusesACodexAgentItCantContinue(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	r.h.restartRows = []RestartRow{codexRestartRow(r)}
	run := r.st.planRestart(r.h.restartRows)
	if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, "Arbor doesn't know which Codex conversation it is in") {
		t.Errorf("no conversation: items %v skipped %v", run.Items, run.Skipped)
	}
	r.child.ResumeID = "t-1"
	r.h.bgCommands = map[int][]string{4242: {"npm run dev"}}
	run = r.st.planRestart(r.h.restartRows)
	if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, "background command") {
		t.Errorf("a background command: items %v skipped %v", run.Items, run.Skipped)
	}
	r.h.bgCommands = nil
	busy := codexRestartRow(r)
	busy.State = "working"
	run = r.st.planRestart([]RestartRow{busy})
	if len(run.Items) != 0 || len(run.Skipped) != 1 || run.Skipped[0].Why != "working right now" {
		t.Errorf("working: items %v skipped %v", run.Items, run.Skipped)
	}
}

func TestACodexAgentInTheProjectFolderIsRefusedWithOneSentence(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	n := ownAgent(t, h, "keen", "keen", "/tmp/proj")
	n.AgentRuntime, n.LiveKey = tree.RuntimeCodex, "codex:keen"
	if _, why := st.planPause(n, false); why != sharedFolderWords {
		t.Errorf("w: %q", why)
	}
	run := st.planRestart([]RestartRow{{Key: "codex:keen", Name: "keen", Runtime: tree.RuntimeCodex, State: "idle", ListID: "keen", Cwd: "/tmp/proj", TmuxName: "keen", Pane: "%1"}})
	if len(run.Skipped) != 1 || run.Skipped[0].Why != sharedFolderWords {
		t.Errorf(":restart: %v", run.Skipped)
	}
	n.ResumeID, n.StoppedByRestart = "t-1", true
	if why := BringBackRefusal(n); why != "keen: "+sharedFolderWords {
		t.Errorf("R: %q", why)
	}
	if restartCandidate(n) {
		t.Error("a Codex agent in the project folder is offered to R")
	}
}

func TestACodexAgentInItsOwnWorktreeIsStoppedByARestartAndBroughtBack(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	r.child.ResumeID, r.child.AgentModel, r.child.AgentEffort = "t-1", "gpt-x", "high"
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
	if why != "" || it.Spec.Runtime != tree.RuntimeCodex || it.Spec.ID != "t-1" || it.Spec.Dir != r.cwt || it.Spec.Model != "gpt-x" || it.Spec.Effort != "high" {
		t.Errorf("restore %q %+v", why, it.Spec)
	}
}

func TestACodexAgentSeenEndingOnTheSameServerEnds(t *testing.T) {
	r := newFoldRig(t, true)
	codexChild(r)
	r.child.ResumeID = "t-1"
	r.h.server = "srv"
	r.h.running = map[int]string{4242: "S4242"}
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	r.h.running = map[int]string{}
	polled(r.h)
	syncTimes(r.st, 4)
	if n := r.h.tree.Get(r.child.ID); n.StoppedByRestart || n.Status != tree.StatusKilled {
		t.Errorf("record %+v", n)
	}
}

func TestClaudeRecordsKeepTheirOwnConversationRules(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	n := ownAgent(t, h, "keen", "term-a", "/tmp/proj")
	if tracking.SharedFolderRefusal(n) != "" || BringBackRefusal(n) != "" {
		t.Errorf("a Claude agent in the project folder is refused: %q %q", tracking.SharedFolderRefusal(n), BringBackRefusal(n))
	}
	if _, why := st.conversationOf(n); why != "Arbor has no conversation id for it" {
		t.Errorf("no id: %q", why)
	}
	if restartCandidate(n) {
		t.Error("a Claude record with no conversation is a restart candidate")
	}
	n.ResumeID = "conv-a"
	if id, why := st.conversationOf(n); id != "conv-a" || why != "" {
		t.Errorf("conversation %q %q", id, why)
	}
	if !restartCandidate(n) || programs.ByRuntime(n.AgentRuntime).SharedFolderReason() != "" {
		t.Error("a Claude record with a conversation is no restart candidate")
	}
}

func TestAConversationRunByHandIsNotResumedOnceTheAgentSpeaks(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "by-hand", r.cwt, time.Minute)
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	if r.child.ResumeID != "by-hand" {
		t.Fatalf("conversation %q: the one conversation of the worktree is the only thing Arbor can see", r.child.ResumeID)
	}
	codexThread(t, home, "its-own", r.cwt, 2*time.Second)
	syncTimes(r.st, 1)
	r.h.restartRows = []RestartRow{codexRestartRow(r)}
	run := r.st.planRestart(r.h.restartRows)
	if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.HasPrefix(run.Skipped[0].Why, noLongerTells) {
		t.Errorf(":restart: items %v skipped %v", run.Items, run.Skipped)
	}
	r.child.StoppedByRestart = true
	if _, why := r.st.restoreItemFor(r.child); !strings.Contains(why, noLongerTells) {
		t.Errorf("R: %q", why)
	}
	if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 {
		t.Errorf("stops %v resumes %v", r.h.stopCalls, r.h.resumes)
	}
}

func TestANewConversationInsideTheAgentStopsARestartBeforeTheStop(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	r.child.ResumeID = "t-1"
	r.h.restartRows = []RestartRow{codexRestartRow(r)}
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 1 {
		t.Fatalf("items %v skipped %v", r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
	}
	codexThread(t, home, "after-new", r.cwt, 9*time.Minute)
	r.press(t, "y")
	if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, noLongerTells) {
		t.Errorf("stops %v resumes %v notice %q", r.h.stopCalls, r.h.resumes, r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n.ResumeID != "t-1" || n.Paused {
		t.Errorf("record %+v", n)
	}
}

func TestRestartChecksTheConversationIsStillSavedBeforeTheStop(t *testing.T) {
	codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	r.child.ResumeID = "t-1"
	r.h.restartRows = []RestartRow{codexRestartRow(r)}
	run := r.st.planRestart(r.h.restartRows)
	if len(run.Items) != 0 || len(run.Skipped) != 1 || run.Skipped[0].Why != "Arbor can't find Codex's conversation t-1 in this agent's folder, so it will not resume it" {
		t.Errorf("items %v skipped %v", run.Items, run.Skipped)
	}
	if len(r.h.stopCalls) != 0 {
		t.Errorf("stopped %v", r.h.stopCalls)
	}
}

func TestThePollReadsCodexFilesOnlyForAnAgentStillLearning(t *testing.T) {
	home := codexHome(t)
	reads := 0
	was := codexThreadsBegan
	codexThreadsBegan = func(since time.Time) []codexcli.Thread {
		reads++
		return was(since)
	}
	t.Cleanup(func() { codexThreadsBegan = was })
	r := newFoldRig(t, true)
	codexChild(r)
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 3)
	if reads != 3 {
		t.Errorf("%d reads in 3 polls while it learns", reads)
	}
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	syncTimes(r.st, 1)
	reads = 0
	syncTimes(r.st, 3)
	if r.child.ResumeID != "t-1" || reads != 0 {
		t.Errorf("conversation %q, %d reads in 3 polls once learned", r.child.ResumeID, reads)
	}
	polled(r.h, AgentEntry{Key: "codex:mine", Runtime: tree.RuntimeCodex, ID: "mine", Name: "mine", State: "idle", TmuxName: "mine", Worktree: r.cwt, SessionBegan: sessionBegan})
	syncTimes(r.st, 2)
	if reads != 0 {
		t.Errorf("%d reads for a Codex agent with no record of a start", reads)
	}
}

func TestRLeavesOutTheRecordsOfAProgramThatIsMissing(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	r.child.ResumeID, r.child.StoppedByRestart = "t-1", true
	keen := ownAgent(t, r.h, "keen", "term-k", "/tmp/proj")
	keen.ResumeID, keen.StoppedByRestart = "conv-k", true
	const noClaude = "Claude Code wasn't found on PATH, so an agent can't start"
	r.st.ProgramMissing = func(k programs.Kind) string {
		if k.IsClaudeCode() {
			return noClaude
		}
		return ""
	}
	r.st.beginRestoreAll()
	if q := r.st.RestorePrompt(); !r.st.RestorePending() || !strings.HasPrefix(q, "Restore 1 agent? y/n (branch: add b;") || !strings.Contains(q, "not offered: keen ("+noClaude+")") {
		t.Errorf("asked %v: %q (notice %q)", r.st.RestorePending(), q, r.h.notice)
	}
	if _, why := r.st.restoreItemFor(keen); why != "keen: "+noClaude {
		t.Errorf("w on it: %q", why)
	}
	r.st.restoreAsk = nil
	r.child.StoppedByRestart = false
	r.st.beginRestoreAll()
	if want := "No agent can be restored now: keen (" + noClaude + ")"; r.st.RestorePending() || r.h.notice != want {
		t.Errorf("asked %v notice %q, want %q", r.st.RestorePending(), r.h.notice, want)
	}
}

func TestTheTestersOrderEndsInARefusal(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	codexThread(t, home, "hand-run", r.cwt, time.Minute)
	syncTimes(r.st, 1)
	if r.child.ResumeID != "hand-run" {
		t.Fatalf("conversation %q", r.child.ResumeID)
	}
	syncTimes(r.st, 1)
	codexThread(t, home, "agent-spoke", r.cwt, 2*time.Second)
	syncTimes(r.st, 1)
	r.h.restartRows = []RestartRow{codexRestartRow(r)}
	r.h.polled = true
	drain(t, r.st, r.st.beginRestartAll(false))
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "add-b: "+noLongerTells) {
		t.Errorf(":restart: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 {
		t.Errorf("stops %v resumes %v", r.h.stopCalls, r.h.resumes)
	}
}

func TestTheRestartQuestionNamesEachProgramsOwnResume(t *testing.T) {
	claude := restartItem{Row: RestartRow{Runtime: tree.RuntimeClaude}}
	codex := restartItem{Row: RestartRow{Runtime: tree.RuntimeCodex}}
	const was = "Each one is stopped and started again with claude --resume in its own folder, under its own name, " +
		"continuing its own conversation, one after another. Nothing is committed and no folder or branch is touched. " +
		"Use it to make agents pick up new Claude Code settings.\n\n"
	if got := restartHow([]restartItem{claude}); got != was {
		t.Errorf("Claude only: %q", got)
	}
	if got := restartHow([]restartItem{codex}); !strings.HasPrefix(got, "Each one is stopped and started again with codex resume in its own folder") ||
		strings.Contains(got, "claude") || strings.Contains(got, "Claude") {
		t.Errorf("Codex only: %q", got)
	}
	if got := restartHow([]restartItem{claude, codex}); !strings.Contains(got, "with claude --resume or codex resume in its own folder") {
		t.Errorf("both: %q", got)
	}
	if got := resumingWords("add-b", programs.ByRuntime(tree.RuntimeCodex)); strings.Contains(got, "Claude") || !strings.Contains(got, "Codex") {
		t.Errorf("w on Codex: %q", got)
	}
	if got := resumingWords("keen", programs.ByRuntime(tree.RuntimeClaude)); got != "Resuming keen... (checking that no other Claude has its conversation)" {
		t.Errorf("w on Claude: %q", got)
	}
}

func TestTheMirrorOrderEndsInARefusal(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	polled(r.h, codexListed("add-b", r.cwt))
	codexThread(t, home, "agent-spoke", r.cwt, 2*time.Second)
	syncTimes(r.st, 1)
	if r.child.ResumeID != "agent-spoke" || r.child.ResumeSince != sessionBegan.Format(time.RFC3339Nano) {
		t.Fatalf("conversation %q since %q", r.child.ResumeID, r.child.ResumeSince)
	}
	codexThread(t, home, "hand-run", r.cwt, time.Minute)
	syncTimes(r.st, 1)
	r.h.restartRows = []RestartRow{codexRestartRow(r)}
	r.h.polled = true
	drain(t, r.st, r.st.beginRestartAll(false))
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "add-b: "+noLongerTells) {
		t.Errorf(":restart: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	r.child.StoppedByRestart = true
	if _, why := r.st.restoreItemFor(r.child); !strings.Contains(why, noLongerTells) {
		t.Errorf("R: %q", why)
	}
	if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 {
		t.Errorf("stops %v resumes %v", r.h.stopCalls, r.h.resumes)
	}
}

func TestWRefusesThePauseBeforeTheStopWhenItCanNoLongerTell(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	polled(r.h, codexListed("add-b", r.cwt))
	codexThread(t, home, "hand-run", r.cwt, time.Minute)
	syncTimes(r.st, 1)
	codexThread(t, home, "agent-spoke", r.cwt, 2*time.Second)
	syncTimes(r.st, 1)
	r.pause(t)
	if r.st.AgentFoldOpen() || !strings.HasPrefix(r.h.notice, "Not paused, as it could not be resumed later: "+noLongerTells) || strings.Count(r.h.notice, " so ") != 1 || len(r.h.stopCalls) != 0 {
		t.Errorf("open %v notice %q stops %v", r.st.AgentFoldOpen(), r.h.notice, r.h.stopCalls)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused {
		t.Errorf("paused: %+v", n)
	}
}

func TestOnePollReadsCodexsFilesOnceForEveryProject(t *testing.T) {
	codexHome(t)
	reads := 0
	was := codexThreadsBegan
	codexThreadsBegan = func(since time.Time) []codexcli.Thread {
		reads++
		return was(since)
	}
	t.Cleanup(func() { codexThreadsBegan = was })
	polledAt := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	threadsOfPoll(polledAt, sessionBegan)
	threadsOfPoll(polledAt, sessionBegan)
	threadsOfPoll(polledAt, sessionBegan.Add(time.Minute))
	if reads != 1 {
		t.Errorf("%d reads in one poll", reads)
	}
	threadsOfPoll(polledAt.Add(15*time.Second), sessionBegan)
	if reads != 2 {
		t.Errorf("%d reads in two polls", reads)
	}
	entries := []AgentEntry{codexListed("a", "/w/a"), {Runtime: tree.RuntimeClaude, SessionBegan: sessionBegan.Add(-time.Hour)}}
	entries[0].SessionBegan = sessionBegan.Add(time.Minute)
	if got := earliestSession(append(entries, codexListed("b", "/w/b"))); !got.Equal(sessionBegan) {
		t.Errorf("earliest %v", got)
	}
}

func TestRLeavesOutTheCodexRecordsWhenCodexIsMissing(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	r.child.ResumeID, r.child.StoppedByRestart = "t-1", true
	keen := ownAgent(t, r.h, "keen", "term-k", "/tmp/proj")
	keen.ResumeID, keen.StoppedByRestart = "conv-k", true
	const noCodex = "Codex wasn't found on PATH, so a Codex agent can't start"
	r.st.ProgramMissing = func(k programs.Kind) string {
		if k.Learns(programs.ConversationOwnFolder) {
			return noCodex
		}
		return ""
	}
	r.st.beginRestoreAll()
	if q := r.st.RestorePrompt(); !r.st.RestorePending() || !strings.HasPrefix(q, "Restore 1 agent? y/n (keen;") || !strings.Contains(q, "not offered: branch: add b ("+noCodex+")") {
		t.Errorf("asked %v: %q (notice %q)", r.st.RestorePending(), q, r.h.notice)
	}
	if _, why := r.st.restoreItemFor(r.child); !strings.HasSuffix(why, ": "+noCodex) {
		t.Errorf("w on it: %q", why)
	}
}

func codexRecords(r *foldRig) []*tree.Node {
	var out []*tree.Node
	for _, n := range r.h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.AgentRuntime == tree.RuntimeCodex {
			out = append(out, n)
		}
	}
	return out
}

func TestAPollDuringACodexResumeMakesNoSecondRecord(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	polled(r.h, codexListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	r.paused(t)
	polled(r.h)
	syncTimes(r.st, 1)
	r.h.cursor = r.child.ID
	cmd := r.st.PauseOrResume()
	if cmd == nil {
		t.Fatalf("no resume: %q", r.h.notice)
	}
	msg := cmd()
	r.h.running = map[int]string{4242: "S4242", 7777: "S7777"}
	listing := codexListed("add-b", r.cwt)
	listing.Pane, listing.PanePID = "%77", 7777
	polled(r.h, listing)
	syncTimes(r.st, 2)
	drain(t, r.st, func() tea.Msg { return msg })
	syncTimes(r.st, 3)
	recs := codexRecords(r)
	n := r.h.tree.Get(r.child.ID)
	if len(recs) != 1 || n.Paused || n.Status == tree.StatusKilled || n.ResumeID != "t-1" || n.WorktreePath != r.cwt {
		for _, x := range recs {
			t.Logf("record %s %q killed=%v paused=%v wt=%q id=%q key=%q pid=%d", x.ID, x.Title, x.Status == tree.StatusKilled, x.Paused, x.WorktreePath, x.ResumeID, x.LiveKey, x.Process.TmuxPID)
		}
		t.Errorf("%d Codex records after a poll landed mid-resume (notice %q, log %q)", len(recs), r.h.notice, r.h.events)
	}
}

func oneCodexRecordOn(t *testing.T, r *foldRig, step string) {
	t.Helper()
	recs := codexRecords(r)
	n := r.h.tree.Get(r.child.ID)
	if len(recs) != 1 || n.Status == tree.StatusKilled || n.ResumeID != "t-1" || n.WorktreePath != r.cwt {
		for _, x := range recs {
			t.Logf("record %s killed=%v paused=%v wt=%q id=%q key=%q", x.ID, x.Status == tree.StatusKilled, x.Paused, x.WorktreePath, x.ResumeID, x.LiveKey)
		}
		t.Fatalf("%s: %d Codex records (notice %q)", step, len(recs), r.h.notice)
	}
}

func TestPauseAndResumeTwiceThenRestartTwiceKeepOneRecordInOneConversation(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	r.h.running = map[int]string{4242: "S4242", 7777: "S7777"}
	listing := codexListed("add-b", r.cwt)
	polled(r.h, listing)
	syncTimes(r.st, 1)
	for round := 1; round <= 2; round++ {
		r.paused(t)
		polled(r.h)
		syncTimes(r.st, 1)
		oneCodexRecordOn(t, r, fmt.Sprintf("pause %d", round))
		r.h.cursor = r.child.ID
		cmd := r.st.PauseOrResume()
		if cmd == nil {
			t.Fatalf("resume %d: %q", round, r.h.notice)
		}
		msg := cmd()
		listing.Pane, listing.PanePID = "%77", 7777
		r.h.sources["codex:add-b"] = SideSource{Folder: r.cwt, ListedPane: "%77"}
		polled(r.h, listing)
		syncTimes(r.st, 1)
		drain(t, r.st, func() tea.Msg { return msg })
		if round == 1 {
			codexThread(t, home, "t-1", r.cwt, 5*time.Minute)
		}
		syncTimes(r.st, 3)
		oneCodexRecordOn(t, r, fmt.Sprintf("resume %d", round))
		if n := r.h.tree.Get(r.child.ID); n.Paused {
			t.Fatalf("resume %d left it paused: %q", round, r.h.notice)
		}
	}
	for round := 1; round <= 2; round++ {
		row := codexRestartRow(r)
		row.Pane = "%77"
		r.h.restartRows = []RestartRow{row}
		r.beginRestart(t)
		if len(r.st.fold.Restart.Items) != 1 {
			t.Fatalf("restart %d: items %v skipped %v", round, r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
		}
		r.press(t, "y")
		syncTimes(r.st, 3)
		oneCodexRecordOn(t, r, fmt.Sprintf("restart %d", round))
	}
	if len(r.h.resumes) != 4 {
		t.Fatalf("resumes %v", r.h.resumes)
	}
	for _, c := range r.h.resumes {
		if c.ID != "t-1" || c.Dir != r.cwt {
			t.Errorf("resumed %+v", c)
		}
	}
}

func TestWRefusesThePauseBeforeTheStopWhenTheConversationFileIsGone(t *testing.T) {
	home := codexHome(t)
	r := newFoldRig(t, true)
	codexChild(r)
	polled(r.h, codexListed("add-b", r.cwt))
	codexThread(t, home, "t-1", r.cwt, time.Minute)
	syncTimes(r.st, 1)
	if n := r.h.tree.Get(r.child.ID); n.ResumeID != "t-1" {
		t.Fatalf("learned %q", n.ResumeID)
	}
	if err := os.RemoveAll(filepath.Join(home, "sessions")); err != nil {
		t.Fatal(err)
	}
	r.pause(t)
	if r.st.AgentFoldOpen() || r.h.notice != "Not paused, as it could not be resumed later: Arbor can't find Codex's conversation t-1 in this agent's folder, so it will not resume it" || len(r.h.stopCalls) != 0 {
		t.Errorf("open %v notice %q stops %v", r.st.AgentFoldOpen(), r.h.notice, r.h.stopCalls)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused {
		t.Errorf("paused: %+v", n)
	}
}
