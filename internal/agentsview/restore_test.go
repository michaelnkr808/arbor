package agentsview

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The Agents view's part of restoring agents after a restart
// (agents_restore.go), and the /clear fixes in the poll's diff and in telling
// Arbor's own agents from outside ones.

// /clear moves a tmux agent to a new conversation id: that is not an end, so
// Recent gets no "vanished" record and no handoff fires. An agent that really
// left still ends.
func TestClearInATmuxAgentIsNotAnEnd(t *testing.T) {
	prev := common.AgentSet{"term-old": {Name: "bm", Tmux: "bm", State: claudecode.StateIdle}}
	next := common.AgentSet{"term-new": {Name: "bm", Tmux: "bm", State: claudecode.StateIdle}}
	if events := DiffAgents(prev, next); len(events) != 0 {
		t.Errorf("/clear gave events %+v", events)
	}
	events := DiffAgents(prev, common.AgentSet{})
	if len(events) != 1 || events[0].Kind != common.EventEnded || events[0].Tmux != "bm" {
		t.Errorf("a real end gave %+v", events)
	}
	// Another agent's session going on does not hide this one's end.
	other := common.AgentSet{"term-x": {Name: "kc", Tmux: "kc", State: claudecode.StateIdle}}
	if events := DiffAgents(prev, other); len(events) != 1 {
		t.Errorf("an end next to another agent gave %+v", events)
	}
}

func TestProcessGoneReadsTheLastPoll(t *testing.T) {
	s, _, _, _ := newState(t)
	s.agents.restore.take(ClaudePollMsg{PIDsRead: true, PIDsAsked: []int{100, 200, 300}, PIDStarts: map[int]string{200: "Sat Nov 14 10:00:00 2026", 300: "Sat Nov 14 11:00:00 2026"}})
	for _, c := range []struct {
		pid         int
		start       string
		gone, known bool
	}{
		{100, "Sat Nov 14 10:00:00 2026", true, true}, // not running
		{200, "Sat Nov 14 10:00:00 2026", false, true},
		{300, "Sat Nov 14 10:00:00 2026", true, true}, // pid reused by another process
		{300, "", false, true},                        // running, and nothing proves it is another
		{400, "x", false, false},                      // not asked
	} {
		if gone, known := s.ProcessGone(c.pid, c.start); gone != c.gone || known != c.known {
			t.Errorf("ProcessGone(%d, %q) = %v %v, want %v %v", c.pid, c.start, gone, known, c.gone, c.known)
		}
	}
}

// A stopped agent has a dim row that w and R act on, and the bottom line counts
// them until R is answered.
func TestAgentsStoppedByARestartGetADimRowAndTheLine(t *testing.T) {
	s, h, _, _ := newState(t)
	n, _ := h.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
	n.StoppedByRestart = true
	var row *Row
	for _, r := range s.AgentRows() {
		if r.Key == NodeRowKey(s.host.Project().ID, n.ID) {
			row = &r
		}
	}
	if row == nil || row.State != StoppedByRestartWords || !row.Dim || row.NodeID != n.ID {
		t.Fatalf("row = %+v", row)
	}
	if got := s.RestoreNote(); got != "1 agent stopped by a restart · R restores it" {
		t.Errorf("note = %q", got)
	}
	m, _ := h.tree.AddAgentNode(tree.RootID, "keen-cedar", tree.NodeAgent, "")
	m.StoppedByRestart = true
	if got := s.RestoreNote(); got != "2 agents stopped by a restart · R restores them" {
		t.Errorf("note = %q", got)
	}
	s.HideRestoreNote()
	if got := s.RestoreNote(); got != "" {
		t.Errorf("after R was answered: %q", got)
	}
}

// The bottom line counts only what R would offer: a project another window
// holds right now (an older Arbor keeps it while it has it open) is left out,
// since R does not offer its agents.
func TestTheLineLeavesOutAProjectHeldElsewhere(t *testing.T) {
	s, h, _, _ := newState(t)
	n, _ := h.tree.AddAgentNode(tree.RootID, "bright-moss", tree.NodeAgent, "")
	n.StoppedByRestart = true
	held := tree.NewManager("held")
	o, _ := held.AddAgentNode(tree.RootID, "keen-cedar", tree.NodeAgent, "")
	o.StoppedByRestart = true
	h.others = []ProjectTree{{ID: "p-held", Tree: held, Held: true}}
	if got := s.RestoreNote(); got != "1 agent stopped by a restart · R restores it" {
		t.Errorf("note = %q, want only the agent R offers", got)
	}
	h.others[0].Held = false
	if got := s.RestoreNote(); got != "2 agents stopped by a restart · R restores them" {
		t.Errorf("once it is free: %q", got)
	}
}

// After /clear (Arbor restarted, so it no longer remembers starting the agent)
// the agent is still Arbor's own: its record is bound to its process (the
// tracking rule, row 3), so the origin table says Arbor started it (row 2),
// never "outside". Another process in its pane is not it.
func TestArborsOwnAgentIsFoundByItsProcessAfterClear(t *testing.T) {
	s, h, _, _ := newState(t)
	n, _ := h.tree.AddAgentNode(tree.RootID, "bm", tree.NodeAgent, "")
	n.ClaudeID, n.ResumeID = "term-old", "old"
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv1", Session: "bm", ID: "%1", First: tracking.Proc{PID: 100, Start: "S1"}}, At: time.Now()})
	s.agents.Sessions = []claudecode.Session{{ID: "term-new", SessionID: "new", PID: 100, Kind: claudecode.KindInteractive}}
	s.agents.TmuxNames = map[string]string{"term-new": "bm"}
	s.agents.TmuxPanes = map[string]string{"term-new": "%1"}
	s.agents.PanePIDs = map[string]int{"term-new": 100}
	s.agents.restore.starts = map[string]string{"term-new": "S1"}
	s.agents.restore.server, s.agents.restore.serverOK = "srv1", true
	if w := s.whoIs(s.agents.Sessions[0]); w.origin != tracking.ByRecord || w.record != n {
		t.Errorf("Arbor's own agent was not found by its process: %+v", w)
	}
	s.agents.Sessions[0].PID = 101
	s.agents.PanePIDs["term-new"] = 101
	if w := s.whoIs(s.agents.Sessions[0]); w.startedByArbor() || w.record != nil {
		t.Errorf("another process in the pane was taken for Arbor's agent: %+v", w)
	}
}

// restoreRig has a conversation "conv" that belongs to dir, and no process
// running it.
func restoreRig(t *testing.T) (*State, string, *[]tmuxdesk.StartOptions) {
	t.Helper()
	s, h, _, _ := newState(t)
	h.home = t.TempDir()
	dir := t.TempDir()
	writeLines(t, filepath.Join(claudeSessionDir(h.home, dir), "conv.jsonl"), `{}`)
	s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
	var calls []tmuxdesk.StartOptions
	s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, oldPID int) (tmuxdesk.Started, bool, error) {
		calls = append(calls, o)
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, true, nil
	})
	return s, dir, &calls
}

func TestRestoreAgentRepeatsWhatArborRecorded(t *testing.T) {
	s, dir, calls := restoreRig(t)
	res, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: dir, Name: "keen", Model: "opus",
		Skip: true, OldPID: 100, OldStart: "S1"})
	if err != nil || res.Name != "keen" || res.Pane != "%5" || res.PID != 55 || !res.Reused {
		t.Fatalf("res %+v err %v", res, err)
	}
	o := (*calls)[0]
	if o.Resume != "conv" || o.Dir != dir || o.Name != "keen" || o.Model != "opus" || !o.SkipPermissions ||
		!o.NameAsSession || o.Program != tmuxdesk.ProgramClaude {
		t.Errorf("options = %+v", o)
	}
	// Without the skip record, a restore asks for permissions like any start.
	if _, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: dir, Name: "keen"}); err != nil || (*calls)[1].SkipPermissions {
		t.Errorf("skip without a record: %+v %v", (*calls)[1], err)
	}
}

func TestRestoreAgentRefusesWhatItCantProve(t *testing.T) {
	s, dir, calls := restoreRig(t)
	if _, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: t.TempDir(), Name: "keen"}); err == nil {
		t.Error("a conversation of another folder was resumed")
	}
	// The recorded process still runs: never a second copy.
	s.SetOutsideOps(t.TempDir(), func(pid int) (string, error) { return "S1", nil }, nil)
	if _, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: dir, Name: "keen", OldPID: 100, OldStart: "S1"}); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Errorf("err = %v", err)
	}
	if _, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: dir, Name: "keen", OldPID: 100}); err == nil {
		t.Error("a running pid with no recorded start was taken as gone")
	}
	if len(*calls) != 0 {
		t.Errorf("tmux was asked %d times", len(*calls))
	}
}

// An agent that was never spoken to has no transcript anywhere: there is
// nothing to continue and nothing to lose, so the restore starts it fresh,
// with everything else as recorded. The old process is still checked, and a
// conversation whose transcript lives in another folder is still refused.
func TestRestoreAgentStartsFreshWithNoTranscript(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	s, dir, calls := restoreRig(t)
	res, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "silent", Dir: dir, Name: "quiet", Model: "haiku",
		Skip: true, OldPID: 100, OldStart: "S1"})
	if err != nil || !res.Fresh || res.Name != "quiet" || res.PID != 55 {
		t.Fatalf("res %+v err %v", res, err)
	}
	o := (*calls)[0]
	if o.Resume != "" || o.Dir != dir || o.Name != "quiet" || o.Model != "haiku" || !o.SkipPermissions || !o.NameAsSession {
		t.Errorf("options = %+v", o)
	}
	// An agent with a transcript is restored as before, not fresh.
	if res, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: dir, Name: "keen"}); err != nil || res.Fresh || (*calls)[1].Resume != "conv" {
		t.Errorf("with a transcript: %+v %v %+v", res, err, (*calls)[1])
	}
	// Its old process still runs: no fresh start beside it.
	s.SetOutsideOps(t.TempDir(), func(pid int) (string, error) { return "S1", nil }, nil)
	if _, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "silent", Dir: dir, Name: "quiet", OldPID: 100, OldStart: "S1"}); err == nil || !strings.Contains(err.Error(), "still running") {
		t.Errorf("err = %v", err)
	}
	if len(*calls) != 2 {
		t.Errorf("tmux was asked %d times", len(*calls))
	}
}

// A doubt is not "nothing to continue": when a session folder can't be read,
// the restore is refused rather than started fresh.
func TestRestoreAgentDoesNotStartFreshOnADoubt(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads any folder")
	}
	s, h, _, _ := newState(t)
	h.home = t.TempDir()
	dir := t.TempDir()
	other := filepath.Join(h.home, ".claude", "projects", "elsewhere")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(other, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(other, 0o755) })
	s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
	calls := 0
	s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
		calls++
		return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, false, nil
	})
	res, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "silent", Dir: dir, Name: "quiet"})
	if err == nil || res.Fresh || calls != 0 {
		t.Errorf("res %+v err %v calls %d", res, err, calls)
	}
}

// Arbor looks for transcripts only under <home>/.claude/projects. When that
// folder is missing, or CLAUDE_CONFIG_DIR puts Claude Code's files elsewhere,
// "no transcript" is not proven, so the restore is refused, never fresh.
func TestRestoreAgentDoesNotStartFreshWhereArborCantSee(t *testing.T) {
	for _, c := range []struct {
		name      string
		configDir bool
	}{{"no projects folder", false}, {"CLAUDE_CONFIG_DIR elsewhere", true}} {
		t.Run(c.name, func(t *testing.T) {
			s, h, _, _ := newState(t)
			h.home = t.TempDir()
			dir := t.TempDir()
			if c.configDir {
				if err := os.MkdirAll(filepath.Join(h.home, ".claude", "projects", "x"), 0o755); err != nil {
					t.Fatal(err)
				}
				t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			} else {
				t.Setenv("CLAUDE_CONFIG_DIR", "")
			}
			s.SetOutsideOps(t.TempDir(), onlyArborRuns, nil)
			calls := 0
			s.SetRestoreStart(func(_ context.Context, o tmuxdesk.StartOptions, _ int) (tmuxdesk.Started, bool, error) {
				calls++
				return tmuxdesk.Started{Name: o.Name, Pane: "%5", PID: 55}, false, nil
			})
			res, err := s.RestoreAgent(context.Background(), RestoreSpec{ID: "silent", Dir: dir, Name: "quiet"})
			if err == nil || res.Fresh || calls != 0 {
				t.Errorf("res %+v err %v calls %d", res, err, calls)
			}
		})
	}
}

// onlyArborRuns is a ps that answers cleanly: Arbor itself runs, nothing else.
func onlyArborRuns(pid int) (string, error) {
	if pid == os.Getpid() {
		return "Sat Nov 14 09:00:00 2026", nil
	}
	return "", errors.New("not running")
}

// When ps gives no clean answer, nothing is judged gone: the poll knows no pid,
// and a restore is refused with a plain reason (fail closed).
func TestAPsWithNoCleanAnswerJudgesNothingGone(t *testing.T) {
	s, _, _, _ := newState(t)
	s.agents.restore.take(ClaudePollMsg{PIDsRead: false, PIDsAsked: []int{100}})
	if gone, known := s.ProcessGone(100, "S1"); gone || known {
		t.Errorf("ProcessGone = %v %v with no clean ps answer", gone, known)
	}
	starts, asked := readStarts(func(int) (string, error) { return "", errors.New("ps failed") }, []int{100})
	if asked != nil || len(starts) != 0 {
		t.Errorf("a failing ps read as clean: %v %v", starts, asked)
	}
	if _, asked := readStarts(onlyArborRuns, []int{100}); !asked[100] {
		t.Error("a clean ps answer read as failed")
	}
	// A recorded pid ps could not be asked about (too big for macOS's ps) is
	// unknown after a clean poll, never gone.
	s.agents.restore.take(ClaudePollMsg{PIDsRead: true, PIDsAsked: answeredPIDs([]int{100, 123456}, map[int]bool{100: true})})
	if gone, known := s.ProcessGone(123456, "S1"); gone || known {
		t.Errorf("an unasked pid: ProcessGone = %v %v", gone, known)
	}
	if gone, known := s.ProcessGone(100, "S1"); !gone || !known {
		t.Errorf("an asked pid that is not running: ProcessGone = %v %v", gone, known)
	}

	r, dir, calls := restoreRig(t)
	r.SetOutsideOps(t.TempDir(), func(int) (string, error) { return "", errors.New("ps failed") }, nil)
	_, err := r.RestoreAgent(context.Background(), RestoreSpec{ID: "conv", Dir: dir, Name: "keen", OldPID: 100, OldStart: "S1"})
	if err == nil || !strings.Contains(err.Error(), "couldn't check") || len(*calls) != 0 {
		t.Errorf("err = %v, tmux asked %d times", err, len(*calls))
	}
}

// The record an agent's row is Arbor's by: the start time must match once one
// is recorded, and a node that stands for no running agent never matches
// (tracking rule rows 1, 3 and 4, through the origin table).
func TestOwnNodeByProcessNeedsTheSameStartAndALiveNode(t *testing.T) {
	s, h, _, _ := newState(t)
	n, _ := h.tree.AddAgentNode(tree.RootID, "bm", tree.NodeAgent, "")
	n.ClaudeID, n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID, n.Process.ClaudeStart = "term-old", "bm", "%1", 100, "S1"
	s.agents.Sessions = []claudecode.Session{{ID: "term-new", SessionID: "new", PID: 100, Kind: claudecode.KindInteractive}}
	s.agents.TmuxNames = map[string]string{"term-new": "bm"}
	s.agents.TmuxPanes = map[string]string{"term-new": "%1"}
	s.agents.restore.starts = map[string]string{"term-new": "S2"}
	record := func() *tree.Node { return s.whoIs(s.agents.Sessions[0]).record }
	if record() != nil {
		t.Error("a process with another start time matched")
	}
	s.agents.restore.starts["term-new"] = "S1"
	if record() != n {
		t.Fatal("the same process did not match")
	}
	for name, change := range map[string]func(){
		"paused":             func() { n.Paused = true },
		"ended by you":       func() { n.EndedByYou = true },
		"stopped by restart": func() { n.StoppedByRestart = true },
		"ended":              func() { n.Status = tree.StatusKilled },
		"folded":             func() { n.Status = tree.StatusFolded },
	} {
		n.Paused, n.EndedByYou, n.StoppedByRestart, n.Status = false, false, false, tree.StatusIdle
		change()
		if record() != nil {
			t.Errorf("%s: matched", name)
		}
	}
}
