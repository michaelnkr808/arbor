package agentops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/procenv"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type cutRig struct {
	st    *State
	h     *fakeHost
	n     *tree.Node
	e     workspace.StartIntent
	entry AgentEntry
	procs map[int]procenv.Process
}

func newCutRig(t *testing.T) *cutRig {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	dir := t.TempDir()
	n := ownAgent(t, h, "keen", "term-conv", dir)
	n.ResumeID, n.Process.ClaudeStart, n.Paused = "conv", "S1", true
	at := time.Now().Add(-5 * time.Second).UTC().Truncate(time.Second)
	e := workspace.StartIntent{Token: "tok", Project: h.Project().ID, Node: n.ID, Name: "keen", Conv: "conv", Dir: dir, Session: "keen",
		Writer: 424242, Server: "srv-1", At: at, WasPID: 100, WasStart: "S1", WasPane: "%1"}
	start := at.Add(time.Second).Format(tracking.PSTimeLayout)
	r := &cutRig{st: st, h: h, n: n, e: e,
		entry: AgentEntry{Key: "claude:L9", Runtime: tree.RuntimeClaude, ID: "L9", Name: "keen", State: "idle", TmuxName: "keen",
			PID: 900, ProcStart: start, SessionID: "conv", Cwd: dir, Pane: "%9", PanePID: 900, PaneStart: start, StartedHere: true},
		procs: map[int]procenv.Process{900: {Argv: []string{"claude", "--resume", "conv", "--name", "keen"}, Env: []string{"HOME=/x", "ARBOR_START_ATTEMPT=tok"}}},
	}
	h.running = map[int]string{900: start}
	h.sessions = []claudecode.Session{{ID: "L9", SessionID: "conv", Cwd: dir, Kind: claudecode.KindInteractive, PID: 900}}
	oldRead := readProcess
	readProcess = func(pid int) (procenv.Process, error) {
		p, ok := r.procs[pid]
		if !ok {
			return procenv.Process{}, procenv.ErrCannotTell
		}
		return p, nil
	}
	t.Cleanup(func() { readProcess = oldRead })
	return r
}

func (r *cutRig) sync(t *testing.T) {
	t.Helper()
	if err := r.h.ws.PutStartIntent(r.e); err != nil {
		t.Fatal(err)
	}
	r.poll()
}

func (r *cutRig) poll() {
	polled(r.h, r.entry)
	r.st.SyncClaudeNodes(time.Now())
}

func (r *cutRig) intentLeft(t *testing.T) bool {
	t.Helper()
	all, err := r.h.ws.StartJournal()
	if err != nil {
		t.Fatal(err)
	}
	_, ok := all[workspace.StartIntentKey(r.e.Project, r.e.Node)]
	return ok
}

func (r *cutRig) agents() int {
	count := 0
	for _, n := range r.h.tree.State().Nodes {
		if n.Type == tree.NodeAgent {
			count++
		}
	}
	return count
}

func (r *cutRig) notHealed(t *testing.T) {
	t.Helper()
	if !r.n.Paused || r.n.Process.TmuxPID != 100 || r.n.Process.TmuxPane != "%1" {
		t.Errorf("the paused record was moved: paused %v pane %q pid %d", r.n.Paused, r.n.Process.TmuxPane, r.n.Process.TmuxPID)
	}
}

func (r *cutRig) logged(t *testing.T, text string) {
	t.Helper()
	if !strings.Contains(strings.Join(r.h.events, "\n"), text) {
		t.Errorf("no log line with %q: %q", text, r.h.events)
	}
}

func TestACutOffStartOfAPausedAgentHealsInTheNextWindow(t *testing.T) {
	r := newCutRig(t)
	r.sync(t)
	if r.n.Paused || r.n.Process.TmuxPID != 900 || r.n.Process.TmuxPane != "%9" || r.n.Process.TmuxSession != "keen" {
		t.Fatalf("not healed: paused %v process %+v", r.n.Paused, r.n.Process)
	}
	if r.intentLeft(t) {
		t.Error("the start note is still there")
	}
	if got := r.h.TrackedNode("L9"); got != r.n {
		t.Errorf("the listing is bound to %v, want the healed record", got)
	}
	if r.agents() != 1 {
		t.Errorf("%d agent records, want 1", r.agents())
	}
	r.logged(t, "runs again: Arbor quit while it was bringing it back")
	if !strings.Contains(r.h.notice, "keen was being brought back when Arbor quit") {
		t.Errorf("notice %q", r.h.notice)
	}
	if len(r.h.noted) != 1 {
		t.Errorf("%d starts noted to the Agents view, want 1", len(r.h.noted))
	}
}

func TestAHealAfterAClearMovesTheRecordToTheNewConversation(t *testing.T) {
	r := newCutRig(t)
	r.entry.SessionID = "conv-2"
	r.h.sessions[0].SessionID = "conv-2"
	r.sync(t)
	if r.n.Paused || r.n.ResumeID != "conv-2" {
		t.Errorf("paused %v conversation %q, want healed in conv-2", r.n.Paused, r.n.ResumeID)
	}
}

func TestASecondWindowFindsNothingLeftToHeal(t *testing.T) {
	r := newCutRig(t)
	r.sync(t)
	events := len(r.h.events)
	r.sync(t)
	if r.n.Paused || r.n.Process.TmuxPID != 900 || r.intentLeft(t) {
		t.Errorf("the second look changed the healed record or kept the note: %+v", r.n.Process)
	}
	if strings.Contains(strings.Join(r.h.events[events:], "\n"), "runs again") {
		t.Error("healed twice")
	}
}

func TestNoHealForAProcessInAnotherConversation(t *testing.T) {
	r := newCutRig(t)
	r.procs[900] = procenv.Process{Argv: []string{"claude", "--resume", "other"}, Env: []string{"ARBOR_START_ATTEMPT=tok"}}
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "does not continue its conversation")
}

func TestNoHealForAForkOfTheConversation(t *testing.T) {
	r := newCutRig(t)
	r.procs[900] = procenv.Process{Argv: []string{"claude", "--resume", "conv", "--fork-session"}, Env: []string{"ARBOR_START_ATTEMPT=tok"}}
	r.sync(t)
	r.notHealed(t)
}

func TestNoHealForAHandStartedCopy(t *testing.T) {
	r := newCutRig(t)
	r.procs[900] = procenv.Process{Argv: []string{"claude", "--resume", "conv"}, Env: []string{"HOME=/x"}}
	r.sync(t)
	r.notHealed(t)
	if !r.intentLeft(t) {
		t.Error("a young note was dropped before its start could be listed")
	}
	r.e.At = time.Now().Add(-2 * tracking.LaunchWindow)
	r.sync(t)
	r.notHealed(t)
	if r.intentLeft(t) {
		t.Error("an old note no process carries was kept")
	}
}

func TestNoHealWhenAHandCopyRunsBesideTheStart(t *testing.T) {
	r := newCutRig(t)
	r.procs[901] = procenv.Process{Argv: []string{"claude", "--resume", "conv"}, Env: []string{"HOME=/x"}}
	r.h.sessions = append(r.h.sessions, claudecode.Session{ID: "L8", SessionID: "conv", Kind: claudecode.KindInteractive, PID: 901})
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "another process has its conversation")
}

func TestNoHealWhileAnotherWindowIsStillStartingIt(t *testing.T) {
	r := newCutRig(t)
	r.h.claimedElsewhere = map[string]bool{"conv": true}
	r.sync(t)
	r.notHealed(t)
	if !r.intentLeft(t) {
		t.Error("the note of a start under way was dropped")
	}
}

func TestNoHealInTheWindowThatWroteTheNote(t *testing.T) {
	r := newCutRig(t)
	r.e.Writer = os.Getpid()
	r.sync(t)
	r.notHealed(t)
	if !r.intentLeft(t) {
		t.Error("this window's own note was dropped")
	}
}

func TestAWriterPidReusedByAnotherProcessDoesNotBlockTheHeal(t *testing.T) {
	r := newCutRig(t)
	r.e.Writer = os.Getppid()
	r.sync(t)
	if r.n.Paused {
		t.Error("a note whose writer's pid runs another process was never healed")
	}
}

func TestAStartThatMayHaveRunKeepsItsNote(t *testing.T) {
	r := newCutRig(t)
	a := r.st.resumeAttempt(r.n, r.e.Project, tree.RuntimeClaude, "keen", r.e.Dir)
	if _, ok := a.Take("keen"); !ok {
		t.Fatal("the attempt was not taken")
	}
	maybe := errors.New("tmux did not answer")
	old := startMayHaveRun
	startMayHaveRun = func(err error) bool { return errors.Is(err, maybe) }
	t.Cleanup(func() { startMayHaveRun = old })
	r.st.handleResumeDone(resumeDoneMsg{NodeID: r.n.ID, Project: r.e.Project, Attempt: a, Err: fmt.Errorf("the agent did not start: %w", maybe)})
	if !r.intentLeft(t) {
		t.Error("a start tmux may have run lost its note")
	}
	r.st.handleResumeDone(resumeDoneMsg{NodeID: r.n.ID, Project: r.e.Project, Attempt: a, Err: errors.New("it ended right after it started")})
	if r.intentLeft(t) {
		t.Error("a start that surely failed kept its note")
	}
}

func TestNoHealFromAStaleNoteWhoseRecordChanged(t *testing.T) {
	r := newCutRig(t)
	r.n.Process.TmuxPID, r.n.Process.ClaudeStart = 300, "S3"
	r.sync(t)
	if r.n.Process.TmuxPID != 300 || !r.n.Paused {
		t.Errorf("the record was moved: %+v", r.n.Process)
	}
	if r.intentLeft(t) {
		t.Error("a note for a record that changed was kept")
	}
}

func TestNoHealFromAStaleNoteOfAnotherTmuxServer(t *testing.T) {
	r := newCutRig(t)
	r.h.server = "srv-2"
	r.sync(t)
	r.notHealed(t)
	if r.intentLeft(t) {
		t.Error("a note from another tmux server was kept")
	}
}

func TestNoHealFromANoteDaysOld(t *testing.T) {
	r := newCutRig(t)
	r.e.At = time.Now().Add(-72 * time.Hour)
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "not when Arbor started it")
	if r.intentLeft(t) {
		t.Error("a days-old note was kept")
	}
}

func TestNoHealForAReusedPid(t *testing.T) {
	r := newCutRig(t)
	r.procs[900] = procenv.Process{Argv: []string{"vim"}, Env: []string{"HOME=/x"}}
	r.e.At = time.Now().Add(-2 * tracking.LaunchWindow)
	r.sync(t)
	r.notHealed(t)
}

func TestNoHealForAChildThatInheritedTheMark(t *testing.T) {
	r := newCutRig(t)
	r.entry.PanePID = 850
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "not its tmux pane's own process")
}

func TestNoHealWhenTwoProcessesCarryTheMark(t *testing.T) {
	r := newCutRig(t)
	r.procs[901] = r.procs[900]
	r.h.sessions = append(r.h.sessions, claudecode.Session{ID: "L8", SessionID: "other", Kind: claudecode.KindInteractive, PID: 901})
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "2 processes carry")
}

func TestNoHealForAProcessInAnotherTmuxSession(t *testing.T) {
	r := newCutRig(t)
	r.entry.TmuxName = "plain"
	r.sync(t)
	r.notHealed(t)
}

func TestNoHealForAProcessInAnotherFolder(t *testing.T) {
	r := newCutRig(t)
	r.entry.Cwd = filepath.Join(r.e.Dir, "elsewhere")
	r.sync(t)
	r.notHealed(t)
}

func TestNoHealWhenAnotherRecordAlreadyHoldsTheProcess(t *testing.T) {
	r := newCutRig(t)
	o := ownAgent(t, r.h, "keen-2", "L9", r.e.Dir)
	o.Outside = true
	o.Process.ClaudePID, o.Process.ClaudeStart = 900, r.entry.ProcStart
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "another record already holds that process")
}

func TestNoHealWhileAProcessCantBeRead(t *testing.T) {
	r := newCutRig(t)
	r.h.sessions = append(r.h.sessions, claudecode.Session{ID: "L7", SessionID: "x", Kind: claudecode.KindInteractive, PID: 777})
	r.sync(t)
	r.notHealed(t)
	if !r.intentLeft(t) || r.agents() != 1 {
		t.Fatalf("after one poll that can't tell: note kept %v, %d records", r.intentLeft(t), r.agents())
	}
	for i := 0; i < r.h.MissesToRemove(); i++ {
		r.poll()
	}
	r.notHealed(t)
	if r.intentLeft(t) {
		t.Error("a note that can never be told was kept for ever")
	}
	r.logged(t, "Arbor could not tell whether it is that start")
}

func TestNoHealWhenTheMarkIsListedTwice(t *testing.T) {
	r := newCutRig(t)
	r.procs[900] = procenv.Process{Argv: r.procs[900].Argv, Env: []string{"ARBOR_START_ATTEMPT=tok", "ARBOR_START_ATTEMPT=tok"}}
	r.e.At = time.Now().Add(-2 * tracking.LaunchWindow)
	r.sync(t)
	r.notHealed(t)
	if !r.intentLeft(t) {
		t.Error("an unclear read was taken as an answer")
	}
}

func TestNoHealWhileTheStartJournalIsDamaged(t *testing.T) {
	r := newCutRig(t)
	path := filepath.Join(r.h.ws.Home(), workspace.StartJournalFile)
	damaged := []byte("{\"starts\": ")
	if err := os.WriteFile(path, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	r.poll()
	r.poll()
	r.notHealed(t)
	if got, _ := os.ReadFile(path); string(got) != string(damaged) {
		t.Errorf("the damaged journal became %q", got)
	}
	lines := 0
	for _, e := range r.h.events {
		if strings.Contains(e, "can't read its start journal") {
			lines++
		}
	}
	if lines != 1 {
		t.Errorf("%d log lines about the damaged journal, want 1: %q", lines, r.h.events)
	}
}

func TestAResumeNotesItsStartAndItsAnswerClearsTheNote(t *testing.T) {
	r := newCutRig(t)
	a := r.st.resumeAttempt(r.n, r.e.Project, tree.RuntimeClaude, "keen", r.e.Dir)
	if a == nil {
		t.Fatal("no attempt for a paused Claude agent")
	}
	if _, ok := a.Take("keen"); !ok {
		t.Fatal("the attempt was not taken")
	}
	all, err := r.h.ws.StartJournal()
	got := all[workspace.StartIntentKey(r.e.Project, r.n.ID)]
	if err != nil || got.Token != a.Token() || got.Conv != "conv" || got.Session != "keen" || got.WasPID != 100 || got.Writer != os.Getpid() || got.Server != "srv-1" {
		t.Fatalf("noted %+v err %v", got, err)
	}
	r.st.handleResumeDone(resumeDoneMsg{NodeID: r.n.ID, Project: r.e.Project, Attempt: a})
	if r.intentLeft(t) {
		t.Error("the answer left the note")
	}
	codex := r.st.resumeAttempt(r.n, r.e.Project, tree.RuntimeCodex, "keen", r.e.Dir)
	if codex != nil {
		t.Error("a Codex resume got an attempt")
	}
}

func TestAStartWhoseNoteFailsSaysItCantHealItself(t *testing.T) {
	r := newCutRig(t)
	if err := os.WriteFile(filepath.Join(r.h.ws.Home(), workspace.StartJournalFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := r.st.resumeAttempt(r.n, r.e.Project, tree.RuntimeClaude, "keen", r.e.Dir)
	if _, ok := a.Take("keen"); ok {
		t.Fatal("an attempt whose note failed was taken")
	}
	r.st.handleResumeDone(resumeDoneMsg{NodeID: r.n.ID, Project: r.e.Project, Attempt: a})
	r.logged(t, "can't come back by itself if Arbor quits")
}

func TestANoteWhoseRecordWasDeletedIsDropped(t *testing.T) {
	r := newCutRig(t)
	if err := r.h.tree.RemoveNode(r.n.ID); err != nil {
		t.Fatal(err)
	}
	r.sync(t)
	if r.intentLeft(t) {
		t.Error("the note of a deleted record was kept")
	}
	if strings.Contains(strings.Join(r.h.events, "\n"), "runs again") {
		t.Errorf("a deleted record was healed: %q", r.h.events)
	}
	r.logged(t, "its record is gone")
}

func TestANoteWhoseRecordChangedNamesWhatChanged(t *testing.T) {
	for want, change := range map[string]func(n *tree.Node){
		"its record has ended":                        func(n *tree.Node) { n.Status = tree.StatusKilled },
		"its record is not paused any more":           func(n *tree.Node) { n.Paused = false },
		"its record follows another conversation now": func(n *tree.Node) { n.ResumeID = "conv-other" },
		"its record follows another process now":      func(n *tree.Node) { n.Process.TmuxPane = "%2" },
	} {
		r := newCutRig(t)
		change(r.n)
		r.sync(t)
		if r.intentLeft(t) {
			t.Errorf("%s: the note was kept", want)
		}
		if r.n.Process.TmuxPID != 100 {
			t.Errorf("%s: the record was moved to %d", want, r.n.Process.TmuxPID)
		}
		r.logged(t, want)
	}
}

func TestNoHealForAProcessStartedBeforeTheNote(t *testing.T) {
	r := newCutRig(t)
	start := r.e.At.Add(-10 * time.Second).Format(tracking.PSTimeLayout)
	r.entry.ProcStart, r.entry.PaneStart = start, start
	r.h.running[900] = start
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "not when Arbor started it")
}

func TestNoHealWhenARecordHoldsTheProcessAsItsAgent(t *testing.T) {
	r := newCutRig(t)
	o := ownAgent(t, r.h, "keen-2", "term-y", r.e.Dir)
	o.Process.TmuxPID, o.Process.TmuxPane = 800, "%4"
	o.Process.AgentPID, o.Process.AgentStart = 900, r.entry.ProcStart
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "another record already holds that process")
}

func TestNoHealWhenARecordNamesTheProcessAsItsPane(t *testing.T) {
	r := newCutRig(t)
	o := ownAgent(t, r.h, "keen-2", "term-y", r.e.Dir)
	o.Process.TmuxPID, o.Process.TmuxPane = 900, "%4"
	r.sync(t)
	r.notHealed(t)
	r.logged(t, "another record already holds that process")
}

func TestNoAttemptForARecordThatIsNotPaused(t *testing.T) {
	r := newCutRig(t)
	r.n.Paused = false
	if a := r.st.resumeAttempt(r.n, r.e.Project, tree.RuntimeClaude, "keen", r.e.Dir); a != nil {
		t.Error("a record that is not paused got a start attempt")
	}
}

func TestANoteThatCantBeRemovedIsSaidOnce(t *testing.T) {
	r := newCutRig(t)
	r.h.server = "srv-2"
	if err := r.h.ws.PutStartIntent(r.e); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(r.h.ws.Home(), workspace.StartJournalFile+".lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	r.poll()
	r.poll()
	stuck := 0
	for _, e := range r.h.events {
		if strings.Contains(e, "its start note could not be removed") {
			stuck++
		}
	}
	if stuck != 1 || !r.intentLeft(t) {
		t.Fatalf("%d lines about the note that can't be removed, want 1; note kept %v: %q", stuck, r.intentLeft(t), r.h.events)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	r.poll()
	if r.intentLeft(t) {
		t.Error("the note was kept once it could be removed")
	}
	r.logged(t, "the tmux server is not the one it started on)")
}
