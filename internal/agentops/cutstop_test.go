package agentops

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/codexcli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type stopRig struct {
	st  *State
	h   *fakeHost
	n   *tree.Node
	k   programs.Kind
	way string
}

func eachStop(t *testing.T, run func(t *testing.T, r *stopRig, stop func() tea.Cmd)) {
	t.Helper()
	wasCodex, wasAgy, wasMuse := codexStanding, agyStanding, museRefusal
	t.Cleanup(func() { codexStanding, agyStanding, museRefusal = wasCodex, wasAgy, wasMuse })
	codexStanding = func(string, string, time.Time, []string) codexcli.Standing { return codexcli.Alone }
	agyStanding = func(string, string) codexcli.Standing { return codexcli.Alone }
	museRefusal = func(string, string, int) string { return "" }
	ways := map[string]func(r *stopRig) tea.Cmd{
		":restart": func(r *stopRig) tea.Cmd {
			r.st.fold = &agentFold{Mode: modeRestartAll, Restart: &restartRun{Items: []restartItem{{NodeID: r.n.ID, Own: true, Session: "keen", Pane: "%1", PanePID: 100,
				Dir: r.n.ClaudeCwd, Name: "keen", ProjectID: "p1", Row: RestartRow{Name: "keen", SessionID: r.n.ResumeID, Runtime: r.k.Runtime, TmuxName: "keen", PID: 100, ProcStart: "S1"}}}}}
			return r.st.restartStep(0)
		},
		"w": func(r *stopRig) tea.Cmd {
			r.h.sources = map[string]SideSource{agentKey(r.n): {Fork: r.n.ResumeID, Folder: r.n.ClaudeCwd, ListedPane: "%1"}}
			r.st.fold = &agentFold{Mode: modePause, Phase: foldReady, Plan: foldPlan{ChildID: r.n.ID, ChildName: "keen", Project: "p1", InFolder: true, Runtime: r.k.Runtime,
				Session: "keen", Pane: "%1", PID: 100, ResumeID: r.n.ResumeID, Worktree: r.n.ClaudeCwd}}
			return r.st.pauseRun()
		},
		"d": func(r *stopRig) tea.Cmd {
			return r.st.deleteStartedRun(agentDelete{NodeID: r.n.ID, Name: "keen", Runtime: r.k.Runtime, Kind: deleteStarted, Session: "keen", Pane: "%1", PID: 100, Quit: r.k.Quit()})
		},
	}
	for _, k := range programs.All() {
		for name, way := range ways {
			t.Run(k.ID+" "+name, func(t *testing.T) {
				st, h := newState(t, newFakeProvider("x"))
				h.ws = workspace.Open(t.TempDir())
				n, conv := ownAgent(t, h, "keen", "a1", t.TempDir()), "conv-a"
				if k.Learns(programs.ConversationNamed) {
					conv, _ = tmuxdesk.NewNamedSessionID(k)
				}
				n.AgentRuntime, n.ResumeID, n.WorktreePath = k.Runtime, conv, n.ClaudeCwd
				tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: h.server, Session: "keen", ID: "%1", First: tracking.Proc{PID: 100, Start: "S1"}}})
				h.running = map[int]string{100: "S1"}
				h.entries = []AgentEntry{{Key: agentKey(n), Runtime: k.Runtime, ID: "a1", Name: "keen", State: "idle", TmuxName: "keen", PID: 100, ProcStart: "S1", SessionID: conv,
					Cwd: n.ClaudeCwd, Worktree: n.ClaudeCwd, Pane: "%1", PanePID: 100}}
				h.polled = true
				was := ProcessGone
				ProcessGone = func(pid int) bool { _, runs := h.running[pid]; return !runs }
				t.Cleanup(func() { ProcessGone = was })
				r := &stopRig{st: st, h: h, n: n, k: k, way: name}
				syncTimes(st, 1)
				if n.Status == tree.StatusKilled || agentNodeCount(h) != 1 {
					t.Fatalf("before the stop: %+v, %d records", n, agentNodeCount(h))
				}
				run(t, r, func() tea.Cmd { return way(r) })
			})
		}
	}
}

func (r *stopRig) wrongEnd() bool {
	return (r.way == "d") != (r.n.Status == tree.StatusKilled && r.n.EndedByYou && r.n.ResumeID == "")
}

func (r *stopRig) writers(t *testing.T, pid int, start string) int {
	t.Helper()
	path := filepath.Join(r.h.ws.Home(), workspace.StartJournalFile)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	var all map[string]map[string]map[string]any
	if err == nil {
		err = json.Unmarshal(data, &all)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range all["stops"] {
		if pid > 0 {
			n["writer"], n["writer_start"] = pid, start
		}
	}
	if data, err = json.Marshal(all); err == nil {
		err = os.WriteFile(path, data, 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	return len(all["stops"])
}

func (r *stopRig) reopen(t *testing.T) {
	t.Helper()
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	r.writers(t, gone.Process.Pid, "then")
	r.st.fold, r.h.book, r.h.notice, r.h.events = nil, Book{}, "", nil
}

func TestAStopCutOffLeavesTheAgentRunningInItsOwnRecord(t *testing.T) {
	eachStop(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		_ = stop()
		r.reopen(t)
		syncTimes(r.st, 3)
		if r.n.Paused || r.n.StoppedByRestart || r.n.Status == tree.StatusKilled || agentNodeCount(r.h) != 1 {
			t.Fatalf("paused %v, stopped %v, %s, %d records", r.n.Paused, r.n.StoppedByRestart, r.n.Status, agentNodeCount(r.h))
		}
		said := r.h.notice + "\n" + strings.Join(r.h.events, "\n")
		if strings.Count(said, "Arbor was cut off while") != 2 || strings.Contains(said, "/exit may stand in its box") != r.k.Quit().Set() {
			t.Errorf("notice %q, log %q", r.h.notice, r.h.events)
		}
		if left := r.writers(t, 0, ""); left != 0 {
			t.Errorf("%d notes are left", left)
		}
		delete(r.h.running, 100)
		r.h.entries = nil
		syncTimes(r.st, 4)
		if r.wrongEnd() || r.way != "d" && r.n.Paused == r.n.StoppedByRestart || agentNodeCount(r.h) != 1 {
			t.Errorf("its stop went through after all: paused %v, stopped %v, %s, %d records", r.n.Paused, r.n.StoppedByRestart, r.n.Status, agentNodeCount(r.h))
		}
	})
}

func TestAStopCutOffAfterItsProcessEndedLeavesAStoppedRecord(t *testing.T) {
	eachStop(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		_ = stop()
		delete(r.h.running, 100)
		r.h.entries = nil
		r.reopen(t)
		syncTimes(r.st, 5)
		if r.wrongEnd() || r.way != "d" && !r.n.Paused && !r.n.StoppedByRestart || agentNodeCount(r.h) != 1 {
			t.Errorf("paused %v, stopped %v, %s, %d records (notice %q)", r.n.Paused, r.n.StoppedByRestart, r.n.Status, agentNodeCount(r.h), r.h.notice)
		}
		if left := r.writers(t, 0, ""); left != 0 {
			t.Errorf("%d notes are left", left)
		}
	})
}

func TestAStopAnotherWindowIsMakingIsLeftToIt(t *testing.T) {
	eachStop(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		_ = stop()
		paused := r.n.Paused
		start, err := claudecode.PSStart(os.Getppid())
		if err != nil {
			t.Skip(err)
		}
		if r.writers(t, os.Getppid(), start) != 1 {
			t.Fatal("the stop is not noted")
		}
		r.st.fold, r.h.book = nil, Book{}
		tracking.ForgetReplaced(r.n)
		syncTimes(r.st, 4)
		if r.n.Paused != paused || agentNodeCount(r.h) != 1 {
			t.Errorf("paused %v, was %v, %d records", r.n.Paused, paused, agentNodeCount(r.h))
		}
	})
}

func TestAnAnsweredStopLeavesNoNote(t *testing.T) {
	eachStop(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		cmd := stop()
		if r.writers(t, 0, "") != 1 {
			t.Fatal("the stop is not noted")
		}
		drain(t, r.st, cmd)
		if left := r.writers(t, 0, ""); left != 0 {
			t.Errorf("%d notes are left (notice %q)", left, r.h.notice)
		}
	})
}

func TestWOnACutOffStopSaysTheAgentRunsAndStartsNothing(t *testing.T) {
	eachStop(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		_ = stop()
		if !r.n.Paused {
			return
		}
		r.reopen(t)
		r.h.cursor = r.n.ID
		drain(t, r.st, r.st.PauseOrResume())
		if r.n.Paused || len(r.h.resumes)+len(r.h.restores) != 0 || !strings.Contains(r.h.notice, "keen still runs: Arbor was cut off while stopping it") {
			t.Errorf("paused %v, resumes %v, restores %v, notice %q", r.n.Paused, r.h.resumes, r.h.restores, r.h.notice)
		}
	})
}

func eachRestart(t *testing.T, run func(t *testing.T, r *stopRig, stop func() tea.Cmd)) {
	eachStop(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		if strings.HasSuffix(t.Name(), ":restart") {
			run(t, r, stop)
		}
	})
}

func (r *stopRig) answers(t *testing.T, stop func() tea.Cmd, err error) string {
	t.Helper()
	r.h.resumeErr, r.h.restoreErr = err, err
	r.h.running[9] = "S9"
	drain(t, r.st, stop())
	return r.h.notice + "\n" + strings.Join(r.h.events, "\n")
}

func TestARestartTmuxAnswersLateRecordsTheAgentItFound(t *testing.T) {
	eachRestart(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		said := r.answers(t, stop, tmuxdesk.LateStartIn(errLateTmux, tmuxdesk.MarkedPane{Session: "keen", Pane: "%9", PID: 9}))
		if !strings.Contains(said, "Restarted 1 agent, ") || strings.Contains(said, "Failed") || strings.Contains(said, "stopped") {
			t.Errorf("said %q", said)
		}
		if p := r.n.Process; r.n.Paused || p.TmuxPane != "%9" || p.TmuxPID != 9 {
			t.Errorf("paused %v, process %+v", r.n.Paused, p)
		}
	})
}

func TestARestartNeverCallsARunningAgentFailedOrStopped(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		says string
	}{
		"it runs":    {tmuxdesk.LateStart(errLateTmux, "keen"), "Restarted 1 agent, "},
		"runs there": {tmuxdesk.AlreadyRuns("keen", "Arbor started it there"), "Restarted 1 agent, "},
		"can't tell": {tmuxdesk.LateStart(errLateTmux, ""), "Arbor can't tell yet whether keen started again"},
	} {
		t.Run(name, func(t *testing.T) {
			eachRestart(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
				if said := r.answers(t, stop, c.err); !strings.Contains(said, c.says) || strings.Contains(r.h.notice, "Failed") || strings.Contains(r.h.notice, "stopped") {
					t.Errorf("said %q", said)
				}
			})
		})
	}
}

func TestRStartsAnAntigravityAgentFreshWhoseConversationNeverBegan(t *testing.T) {
	for _, c := range []struct {
		name, id string
		before   func(t *testing.T, agy string, r *foldRig)
	}{
		{"none at all", "", func(*testing.T, string, *foldRig) {}},
		{"one from before", "", func(t *testing.T, agy string, r *foldRig) { agyWrote(t, agy, r.cwt, agyConv, -time.Hour) }},
		{"its own", agyConv, func(t *testing.T, agy string, r *foldRig) { agyWrote(t, agy, r.cwt, agyConv, time.Minute) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			agy := agyHome(t)
			r := newFoldRig(t, true)
			agyChild(r)
			paneStarted(r)
			c.before(t, agy, r)
			restoreStoppedAs(t, r, c.id == "")
			if c.id != "" {
				checkResumed(t, r, c.id)
				return
			}
			checkStartedNew(t, r)
			if !strings.Contains(r.h.notice, "as a new conversation: it stopped before Arbor learned which conversation it was in") {
				t.Errorf("notice %q", r.h.notice)
			}
		})
	}
}

func (r *stopRig) goesAway() {
	delete(r.h.running, 100)
	r.h.entries = nil
}

func TestARestartCutOffBeforeTheNewStartIsOfferedByR(t *testing.T) {
	eachRestart(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		for _, late := range []bool{false, true} {
			r.n.StoppedByRestart = false
			r.h.running[100] = "S1"
			_ = stop()
			r.reopen(t)
			if late {
				syncTimes(r.st, 1)
			}
			r.goesAway()
			syncTimes(r.st, 3)
			if !r.n.StoppedByRestart || r.n.Paused {
				t.Fatalf("late %v: stopped %v, paused %v", late, r.n.StoppedByRestart, r.n.Paused)
			}
			if says := "keen was stopped by :restart, and Arbor was cut off before it started it again; R brings it back"; r.h.notice != says {
				t.Errorf("late %v: notice %q", late, r.h.notice)
			}
			if nodes := r.st.RestoreNodes(); len(nodes) != 1 || nodes[0] != r.n {
				t.Errorf("late %v: R has %v", late, nodes)
			}
		}
	})
}

func TestARestartCutOffWhileItStartsAgainWaitsForThatStart(t *testing.T) {
	eachRestart(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		_ = stop()
		note := workspace.StartNote{Token: strings.Repeat("ab", 16), Project: "p1", Node: r.n.ID, Name: "keen", Session: "keen", At: time.Now()}
		if err := r.h.ws.PutStartNote(note); err != nil {
			t.Fatal(err)
		}
		r.goesAway()
		r.reopen(t)
		syncTimes(r.st, 2)
		if !r.n.Paused || r.n.StoppedByRestart || r.h.notice != "" {
			t.Fatalf("paused %v, stopped %v, notice %q", r.n.Paused, r.n.StoppedByRestart, r.h.notice)
		}
		if err := r.h.ws.DropStartNote(note.Token); err != nil {
			t.Fatal(err)
		}
		syncTimes(r.st, 1)
		if !r.n.StoppedByRestart {
			t.Errorf("the start is over and R does not offer it: %q", r.h.notice)
		}
	})
}

type noTmuxHost struct {
	*fakeHost
	t *testing.T
}

func (h noTmuxHost) Identifier() func(context.Context, int) (string, string) {
	return func(context.Context, int) (string, string) {
		h.t.Error("tmux is asked on the screen thread")
		return "", ""
	}
}

func TestLookingAtACutOffStopAsksTmuxNothing(t *testing.T) {
	eachStop(t, func(t *testing.T, r *stopRig, stop func() tea.Cmd) {
		_ = stop()
		r.reopen(t)
		r.st.host = noTmuxHost{r.h, t}
		syncTimes(r.st, 3)
		r.goesAway()
		syncTimes(r.st, 3)
	})
}

func TestAHandStartedAgentWhoseStopWasCutOffComesBackWithW(t *testing.T) {
	launch := RestartLaunch{Args: []string{"claude", "--name", "Kit", "--verbose"}, Flags: []string{"--verbose"}}
	ways := map[string]func(st *State, n *tree.Node) tea.Cmd{
		":restart": func(st *State, n *tree.Node) tea.Cmd {
			st.fold = &agentFold{Mode: modeRestartAll, Restart: &restartRun{Items: []restartItem{{NodeID: n.ID, Dir: n.ClaudeCwd, Name: "keen", ProjectID: "p1", Launch: launch,
				Row: RestartRow{Name: "keen", SessionID: "conv-a", Runtime: tree.RuntimeClaude, TmuxName: "keen", PID: 100, ProcStart: "S1", Cwd: n.ClaudeCwd}}}}}
			return st.restartStep(0)
		},
		"w": func(st *State, n *tree.Node) tea.Cmd { return st.outsideStopRun(n, 100, "S1") },
	}
	for name, way := range ways {
		for _, late := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s late=%v", name, late), func(t *testing.T) {
				st, h := newState(t, newFakeProvider("x"))
				h.ws = workspace.Open(t.TempDir())
				n := ownAgent(t, h, "keen", "a1", t.TempDir())
				n.Outside, n.ResumeID = true, "conv-a"
				n.Process = tree.Process{TmuxSession: "keen", ClaudePID: 100, ClaudeStart: "S1"}
				h.running = map[int]string{100: "S1"}
				h.entries = []AgentEntry{{Key: agentKey(n), Runtime: tree.RuntimeClaude, ID: "a1", Name: "keen", State: "idle", TmuxName: "keen", PID: 100, ProcStart: "S1", SessionID: "conv-a", Cwd: n.ClaudeCwd, Outside: true}}
				h.polled = true
				was := ProcessGone
				ProcessGone = func(pid int) bool { _, runs := h.running[pid]; return !runs }
				t.Cleanup(func() { ProcessGone = was })
				r := &stopRig{st: st, h: h, n: n}
				_ = way(st, n)
				r.reopen(t)
				if late {
					syncTimes(st, 1)
				}
				r.goesAway()
				syncTimes(st, 4)
				if n.Outside || !n.Paused || n.Status == tree.StatusKilled || !strings.Contains(h.notice, "w brings it back") {
					t.Fatalf("outside %v, paused %v, %s, notice %q", n.Outside, n.Paused, n.Status, h.notice)
				}
				if name == ":restart" && (n.AgentFlags != tmuxdesk.JoinFlags(launch.Flags) || n.AgentName != "Kit") {
					t.Errorf("its flags are %q, its name %q", n.AgentFlags, n.AgentName)
				}
				h.outsideStopRefusal = "that process is gone"
				h.cursor = n.ID
				drain(t, st, st.PauseOrResume())
				if len(h.resumes) != 1 || h.resumes[0].ID != "conv-a" || n.Paused {
					t.Errorf("resumes %+v, paused %v, notice %q", h.resumes, n.Paused, h.notice)
				}
			})
		}
	}
}

func TestROffersOnlyTheAntigravityAgentsItCanStart(t *testing.T) {
	since := sessionBegan.Add(time.Minute)
	for _, c := range []struct {
		name  string
		list  func(dir string) string
		asked bool
	}{
		{"two by hand in another folder", func(string) string { return `{"/elsewhere": "` + agyOther + `"}` }, true},
		{"a list that can't be read", func(string) string { return "{" }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			agy := agyHome(t)
			r := newFoldRig(t, true)
			agyChild(r)
			paneStarted(r)
			r.child.StoppedByRestart = true
			agyWrite(t, filepath.Join(agy, "cache", "last_conversations.json"), c.list(r.cwt), since)
			for _, id := range []string{agyConv, agyOther} {
				agyWrite(t, filepath.Join(agy, "conversations", id+".db"), "", since)
			}
			drain(t, r.st, r.st.beginRestoreAll())
			if r.st.RestorePending() != c.asked {
				t.Fatalf("asked %v, notice %q", r.st.RestorePending(), r.h.notice)
			}
			if !c.asked {
				if !strings.Contains(r.h.notice, "can't be read") {
					t.Errorf("notice %q", r.h.notice)
				}
				return
			}
			r.h.restoreRes = &RestoreResult{Pane: tracking.Pane{Session: r.child.Process.TmuxSession, ID: "%88", First: tracking.Proc{PID: 8888}}, Fresh: true}
			drain(t, r.st, r.st.RestoreKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}))
			checkStartedNew(t, r)
		})
	}
}
