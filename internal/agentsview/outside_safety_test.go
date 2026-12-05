package agentsview

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

// The fixes after the safety review of adopting outside sessions.

func TestAResumeIsRefusedWhileALiveCardNamesThatConversation(t *testing.T) {
	s, _, alpha, _ := newState(t)
	dir := t.TempDir()
	procs := &fakeProcs{starts: map[int]string{7001: procA}}
	s.SetOutsideOps(dir, procs.ps, nil)
	// the owner ran "claude --resume sid-1" in their own shell after the stop
	writeCard(t, dir, 7001, "sid-1", alpha.Path, procA, "idle")
	_, err := s.ResumeAgent(context.Background(), tree.RuntimeClaude, "sid-1", alpha.Path, "x", false)
	if err == nil || !strings.Contains(err.Error(), "running right now") || !strings.Contains(err.Error(), "7001") {
		t.Fatalf("err = %v, want a refusal naming the running process", err)
	}
	// once that process is gone, a stale card does not block it (the next refusal is another one)
	procs.kill(7001)
	if _, err := s.resumeSession(tree.RuntimeClaude, "sid-1", alpha.Path); err != nil && strings.Contains(err.Error(), "running right now") {
		t.Fatalf("a dead process must not block a resume: %v", err)
	}
}

func TestTwoLiveCardsOnOneConversationAreNotAdoptedAndWRefuses(t *testing.T) {
	list := []claudecode.Session{
		{ID: "term-a", PID: 100, Kind: claudecode.KindInteractive},
		{ID: "term-a", PID: 101, Kind: claudecode.KindInteractive},
	}
	cards := map[int]claudecode.Card{
		100: {PID: 100, SessionID: "same", ProcStart: procA, Tmux: "p:@1.%1"},
		101: {PID: 101, SessionID: "same", ProcStart: procB, Tmux: "p:@1.%2"},
	}
	tm := tmuxResult{Names: map[string]string{"term-a": "p"}, Panes: map[string]string{"term-a": "%1"}, PanePIDs: map[string]int{"term-a": 9}}
	if got := outsideSessions(list, cards, tm); len(got) != 0 {
		t.Fatalf("neither process may be adopted while they share a conversation: %+v", got)
	}

	s, _, _, _ := newState(t)
	dir := t.TempDir()
	procs := &fakeProcs{starts: map[int]string{100: procA, 101: procB}}
	signalled := 0
	s.SetOutsideOps(dir, procs.ps, func(int, syscall.Signal) error { signalled++; return nil })
	writeCard(t, dir, 100, "same", "/w", procA, "idle")
	writeCard(t, dir, 101, "same", "/w", procB, "idle")
	n := &tree.Node{Type: tree.NodeAgent, Outside: true, Process: tree.Process{ClaudePID: 100, ClaudeStart: procA}}
	if why := s.OutsideStopRefusal(n); !strings.Contains(why, "Two running sessions") {
		t.Errorf("refusal = %q", why)
	}
	if err := s.OutsideStop(context.Background(), 100, procA); err == nil || signalled != 0 {
		t.Errorf("a stop with two cards on one conversation must not signal: err %v, signals %d", err, signalled)
	}
	// a busy session may still be asked about (the question says it is mid-turn)
	procs.kill(101)
	_ = os.Remove(filepath.Join(dir, "101.json"))
	writeCard(t, dir, 100, "same", "/w", procA, "busy")
	if why := s.OutsideStopRefusal(n); why != "" {
		t.Errorf("busy must not refuse the question: %q", why)
	}
}

func TestASessionArborStartedIsNeverMarkedOutsideAfterARestart(t *testing.T) {
	s, h, alpha, _ := newState(t)
	sess := claudecode.Session{ID: "term-a", SessionID: "a", Cwd: alpha.Path, Kind: claudecode.KindInteractive, PID: 100, State: claudecode.StateIdle}
	place(s, map[string]workspaceProject{"term-a": alpha}, sess)
	a := &s.agents
	a.TmuxNames, a.TmuxPanes = map[string]string{"term-a": "mine"}, map[string]string{"term-a": "%1"}
	a.Outside = map[string]OutsideSession{"term-a": {PID: 100, ProcStart: procA, SessionID: "a", Cwd: alpha.Path}}
	// the saved record of the tmux session Arbor made, bound to this
	// process by the tracking rule, says it is Arbor's own (origin row 2)
	a.restore.starts = map[string]string{"term-a": procA}
	rec, err := h.tree.AddAgentNode(tree.RootID, "mine", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	rec.ClaudeID, rec.Kept = "term-a", true
	tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv", Session: "mine", ID: "%1", First: tracking.Proc{PID: 100, Start: procA}}, At: time.Now()})
	for _, r := range s.treeRows() {
		if r.Session != nil && r.Outside != nil {
			t.Fatalf("an agent Arbor started was marked outside: %+v", r.Mark)
		}
	}
	// the same session with no such record is outside
	if err := h.tree.RemoveNode(rec.ID); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range s.treeRows() {
		found = found || (r.Session != nil && r.Outside != nil)
	}
	if !found {
		t.Fatal("a session with no record of Arbor starting it must be outside")
	}
}

func TestACardThatIsAPipeOrALinkOrTooBigIsNeverReadOrHangsThePoll(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "11.json"), 0o600); err != nil {
		t.Skip("no fifo here")
	}
	real := filepath.Join(t.TempDir(), "real.json")
	writeCard(t, filepath.Dir(real), 12, "s", "/w", procA, "idle")
	if err := os.Rename(filepath.Join(filepath.Dir(real), "12.json"), real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(dir, "12.json")); err != nil {
		t.Fatal(err)
	}
	big := `{"pid":13,"sessionId":"s","procStart":"x","pad":"` + strings.Repeat("a", 300<<10) + `"}`
	if err := os.WriteFile(filepath.Join(dir, "13.json"), []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan []claudecode.Card, 1)
	go func() { done <- claudecode.ReadCards(dir) }()
	select {
	case cards := <-done:
		if len(cards) != 0 {
			t.Fatalf("cards = %+v, want none", cards)
		}
	case <-timeAfterSecond():
		t.Fatal("reading a pipe hung the poll")
	}
}

func TestOnePSCallAnswersForEveryPid(t *testing.T) {
	// A child the test started and already reaped: its pid is not running.
	child := exec.Command("true")
	if err := child.Run(); err != nil {
		t.Fatal(err)
	}
	dead := child.Process.Pid
	got := claudecode.PSStarts([]int{os.Getpid(), dead, 1, 100000, -5})
	if len(got) != 1 || got[os.Getpid()] == "" {
		t.Fatalf("starts = %v, want only this process", got)
	}
	self, err := claudecode.PSStart(os.Getpid())
	if err != nil || self != got[os.Getpid()] {
		t.Fatalf("the batch %q and the single read %q differ (%v)", got[os.Getpid()], self, err)
	}
}

func timeAfterSecond() <-chan time.Time { return time.After(2 * time.Second) }

type workspaceProject = workspace.Project
