package agentops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type savingHost struct {
	*fakeHost
	path string
}

func (h *savingHost) Persist() {
	h.fakeHost.Persist()
	if err := tree.Save(h.path, h.tree.State()); err != nil {
		h.t.Error(err)
	}
}

type handRig struct {
	stopRig
	save *savingHost
	row  RestartRow
}

func newHandRig(t *testing.T) *handRig {
	t.Helper()
	st, h := newState(t, newFakeProvider("x"))
	h.ws = workspace.Open(t.TempDir())
	r := &handRig{stopRig: stopRig{st: st, h: h}, save: &savingHost{h, filepath.Join(t.TempDir(), "session.json")}}
	st.host = r.save
	was := ProcessGone
	ProcessGone = func(pid int) bool { _, runs := h.running[pid]; return !runs }
	t.Cleanup(func() { ProcessGone = was })
	h.running = map[int]string{4242: startA, 5000: startB}
	r.lists("sid-1")
	syncTimes(st, 1)
	r.save.Persist()
	r.n = outsideNodes(h)[0]
	h.cursor = r.n.ID
	r.row = RestartRow{Key: "claude:term-sid-1", Name: "proj", ProjectID: "p1", Runtime: tree.RuntimeClaude, State: "idle", ListID: "term-sid-1", SessionID: "sid-1",
		Cwd: "/work/repo", TmuxName: "proj", Pane: "%35", PID: 4242, ProcStart: startA, Outside: true}
	h.restartRows = []RestartRow{r.row}
	return r
}

func (r *handRig) lists(sids ...string) {
	r.h.polled, r.h.entries = true, nil
	for _, sid := range sids {
		pid, start := 4242, startA
		if sid != "sid-1" {
			pid, start = 5000, startB
		}
		e := outsideEntry(sid, pid, start, "/work/repo", "idle")
		if sid != "sid-1" {
			e.Name, e.TmuxName, e.TmuxSession, e.Pane, e.PanePID = "other", "other", "other", "%36", 901
		}
		r.h.entries = append(r.h.entries, e)
	}
}

func (r *handRig) openAgain(t *testing.T) {
	t.Helper()
	r.reopen(t)
	state, err := tree.Load(r.save.path)
	if err != nil {
		t.Fatal(err)
	}
	if r.h.tree, err = tree.NewManagerFromState(state); err != nil {
		t.Fatal(err)
	}
}

func (r *handRig) records() []*tree.Node {
	var out []*tree.Node
	for _, n := range r.h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.ResumeID == "sid-1" {
			out = append(out, n)
		}
	}
	return out
}

func eachHandStop(t *testing.T, run func(t *testing.T, r *handRig, stop func() tea.Cmd)) {
	t.Helper()
	for name, way := range map[string]func(r *handRig) tea.Cmd{
		":restart": func(r *handRig) tea.Cmd {
			r.st.fold = &agentFold{Mode: modeRestartAll, Restart: &restartRun{Items: []restartItem{{NodeID: r.n.ID, Dir: "/work/repo", Name: "proj", ProjectID: "p1", Row: r.row}}}}
			return r.st.restartStep(0)
		},
		":close": func(r *handRig) tea.Cmd { return r.st.StopToStartAgain(r.row.Key) },
		"p":      func(r *handRig) tea.Cmd { return r.st.StopLikeRestart(r.row.Key) },
		"w": func(r *handRig) tea.Cmd {
			drain(r.h.t, r.st, r.st.PauseOrResume())
			return r.st.StopKey(keyOf("y"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newHandRig(t)
			run(t, r, func() tea.Cmd { return way(r) })
		})
	}
}

func TestAHandStartedAgentIsBackAfterACutOffStopAndAReopenFromDisk(t *testing.T) {
	for name, listed := range map[string][]string{"alone": nil, "another agent by hand": {"sid-2"}} {
		t.Run(name, func(t *testing.T) {
			eachHandStop(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
				if stop() == nil {
					t.Fatalf("nothing is stopped: %q", r.h.notice)
				}
				delete(r.h.running, 4242)
				r.lists(listed...)
				r.openAgain(t)
				syncTimes(r.st, 5)
				all := r.records()
				if len(all) != 1 || !all[0].Paused || all[0].Outside || all[0].Status == tree.StatusKilled || agentNodeCount(r.h) != 1+len(listed) {
					t.Fatalf("records %+v of %d, notice %q", all, agentNodeCount(r.h), r.h.notice)
				}
				if left := r.writers(t, 0, ""); left != 0 {
					t.Errorf("%d notes are left", left)
				}
				r.openAgain(t)
				syncTimes(r.st, 3)
				if all = r.records(); len(all) != 1 || !all[0].Paused {
					t.Fatalf("after another reopen: %+v", all)
				}
				r.h.outsideStopRefusal, r.h.cursor = "that process is gone", all[0].ID
				drain(t, r.st, r.st.PauseOrResume())
				if len(r.h.resumes) != 1 || r.h.resumes[0].ID != "sid-1" || all[0].Paused || len(r.records()) != 1 {
					t.Errorf("resumes %+v, paused %v, notice %q", r.h.resumes, all[0].Paused, r.h.notice)
				}
			})
		})
	}
}

func TestAHandStartedAgentThatStillRunsAfterACutOffStopHasOneRow(t *testing.T) {
	eachHandStop(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
		_ = stop()
		r.openAgain(t)
		syncTimes(r.st, 3)
		all := r.records()
		if len(all) != 1 || all[0].Paused || !all[0].Outside || !strings.Contains(r.h.notice, "still runs") {
			t.Fatalf("records %+v, notice %q", all, r.h.notice)
		}
		delete(r.h.running, 4242)
		r.lists()
		syncTimes(r.st, 4)
		if all = r.records(); len(all) != 1 || !all[0].Paused || all[0].Outside {
			t.Errorf("it ended just after: %+v, notice %q", all, r.h.notice)
		}
	})
}

func TestAFinishedStopOfAHandStartedAgentIsNotPutBackTwice(t *testing.T) {
	eachHandStop(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
		cmd := stop()
		path := filepath.Join(r.h.ws.Home(), workspace.StartJournalFile)
		note, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		drain(t, r.st, cmd)
		delete(r.h.running, 4242)
		r.lists()
		if err := os.WriteFile(path, note, 0o600); err != nil {
			t.Fatal(err)
		}
		r.openAgain(t)
		syncTimes(r.st, 1)
		if all := r.records(); len(all) != 1 {
			t.Errorf("records %+v", all)
		}
	})
}

func TestAStopThatCannotBeNotedStopsNoHandStartedAgent(t *testing.T) {
	eachHandStop(t, func(t *testing.T, r *handRig, stop func() tea.Cmd) {
		if err := os.MkdirAll(filepath.Join(r.h.ws.Home(), workspace.StartJournalFile, "in the way"), 0o755); err != nil {
			t.Fatal(err)
		}
		drain(t, r.st, stop())
		if len(r.h.outsideStops)+len(r.h.resumes)+len(r.h.stopCalls) != 0 || r.n.Paused || !r.n.Outside {
			t.Errorf("stops %v, resumes %v, paused %v", r.h.outsideStops, r.h.resumes, r.n.Paused)
		}
		if !strings.Contains(r.h.notice+strings.Join(r.h.events, "\n"), workspace.StartJournalFile+" can't be written") {
			t.Errorf("notice %q, log %q", r.h.notice, r.h.events)
		}
	})
}

func TestADeleteCutOffLeavesNoHandStartedAgent(t *testing.T) {
	r := newHandRig(t)
	_ = r.st.deleteOutsideRun(agentDelete{NodeID: r.n.ID, Name: "proj", Runtime: tree.RuntimeClaude, ClaudePID: 4242, ClaudeStart: startA})
	delete(r.h.running, 4242)
	r.lists()
	r.openAgain(t)
	syncTimes(r.st, 3)
	if all := r.records(); len(all) != 0 || r.writers(t, 0, "") != 0 {
		t.Errorf("records %+v, notice %q", all, r.h.notice)
	}
}
