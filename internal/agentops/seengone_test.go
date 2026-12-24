package agentops

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tmuxdesk"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

type seenRig struct {
	t      *testing.T
	st     *State
	h      *fakeHost
	k      programs.Kind
	agents map[string]AgentEntry
}

func eachQuit(t *testing.T, names []string, run func(t *testing.T, r *seenRig)) {
	t.Helper()
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			st, h := newState(t, newFakeProvider("x"))
			h.ws, h.server, h.running = workspace.Open(t.TempDir()), "100:1", map[int]string{}
			r := &seenRig{t: t, st: st, h: h, k: k, agents: map[string]AgentEntry{}}
			for i, name := range names {
				pid, pane := 100+i, "%"+string(rune('1'+i))
				n, conv := ownAgent(t, h, name, "id-"+name, t.TempDir()), "conv-"+name
				if k.Learns(programs.ConversationNamed) {
					conv, _ = tmuxdesk.NewNamedSessionID(k)
				}
				n.AgentRuntime, n.ResumeID, n.WorktreePath = k.Runtime, conv, n.ClaudeCwd
				tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: h.server, Session: name, ID: pane, First: tracking.Proc{PID: pid, Start: "S1"}}, At: time.Now().Add(-time.Minute)})
				h.running[pid] = "S1"
				r.agents[name] = AgentEntry{Key: agentKey(n), Runtime: k.Runtime, ID: "id-" + name, Name: name, State: "idle", TmuxName: name, PID: pid, ProcStart: "S1", SessionID: conv,
					Cwd: n.ClaudeCwd, Worktree: n.ClaudeCwd, Pane: pane, PanePID: pid}
			}
			r.lists(names...)
			syncTimes(st, 2)
			run(t, r)
		})
	}
}

func (r *seenRig) lists(names ...string) {
	r.h.polled, r.h.entries = true, nil
	for _, name := range names {
		r.h.entries = append(r.h.entries, r.agents[name])
	}
}

func (r *seenRig) quits(names ...string) {
	for _, name := range names {
		delete(r.h.running, r.agents[name].PID)
	}
}

func (r *seenRig) serverDies() {
	r.t.Helper()
	path := filepath.Join(r.t.TempDir(), "session.json")
	if err := tree.Save(path, r.h.tree.State()); err != nil {
		r.t.Fatal(err)
	}
	saved, err := tree.Load(path)
	if err != nil {
		r.t.Fatal(err)
	}
	for id, n := range saved.Nodes {
		if at := r.h.tree.Get(id); at != nil {
			*at = *n
		}
	}
	r.h.book, r.h.notice, r.h.events, r.h.server, r.h.running = Book{}, "", nil, "200:2", map[int]string{}
	r.lists()
	syncTimes(r.st, 4)
}

func (r *seenRig) offers() string {
	r.st.beginRestoreAll()
	if !r.st.RestorePending() {
		return ""
	}
	return r.st.RestorePrompt()
}

func TestROffersNoAgentThatQuitBeforeTheTmuxServerDied(t *testing.T) {
	eachQuit(t, []string{"keen", "calm"}, func(t *testing.T, r *seenRig) {
		r.quits("keen")
		r.lists("calm")
		syncTimes(r.st, 1)
		r.serverDies()
		q := r.offers()
		if !strings.HasPrefix(q, "Restore 1 agent? y/n (calm;") || strings.Contains(q, "keen") {
			t.Errorf("R asks %q, want calm alone", q)
		}
		if n := agentTitled(t, r.h, "keen"); n.StoppedByRestart || n.Status != tree.StatusKilled {
			t.Errorf("the agent that quit: stopped by a restart %v, %s", n.StoppedByRestart, n.Status)
		}
	})
}

func TestROffersAgentsWhoseEndArborDidNotSeeAndSaysSo(t *testing.T) {
	eachQuit(t, []string{"keen", "calm"}, func(t *testing.T, r *seenRig) {
		r.quits("keen")
		r.serverDies()
		if q := r.offers(); !strings.HasPrefix(q, "Restore 2 agents? y/n (") || !strings.Contains(q, "Arbor did not see their end, so can't tell if one had quit by itself") {
			t.Errorf("R asks %q", q)
		}
	})
}

func TestRSaysNothingOfAnEndArborWatched(t *testing.T) {
	eachQuit(t, []string{"keen", "calm"}, func(t *testing.T, r *seenRig) {
		r.quits("keen", "calm")
		r.lists()
		r.h.server = ""
		syncTimes(r.st, 4)
		if q := r.offers(); !strings.HasPrefix(q, "Restore 2 agents? y/n (") || strings.Contains(q, "can't tell") {
			t.Errorf("R asks %q", q)
		}
	})
}

func TestAgentsThatAllWentAtOnceAreOfferedUntilTheServerOutlivesThem(t *testing.T) {
	for polls, want := range map[int]string{1: "Restore 2 agents? y/n (", 2: ""} {
		eachQuit(t, []string{"keen", "calm"}, func(t *testing.T, r *seenRig) {
			r.quits("keen", "calm")
			r.lists()
			syncTimes(r.st, polls)
			r.serverDies()
			if q := r.offers(); !strings.HasPrefix(q, want) || want == "" && q != "" {
				t.Errorf("after %d polls R asks %q, want %q", polls, q, want)
			}
		})
	}
}

func TestAnAgentStartedAgainIsOfferedAgain(t *testing.T) {
	eachQuit(t, []string{"keen", "calm"}, func(t *testing.T, r *seenRig) {
		r.quits("keen")
		r.lists("calm")
		syncTimes(r.st, 1)
		n := agentTitled(t, r.h, "keen")
		if !tracking.SeenGone(n) {
			t.Fatalf("its end was not noted: %+v", n.Process)
		}
		r.h.running[300] = "S3"
		tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: r.h.server, Session: "keen", ID: "%9", First: tracking.Proc{PID: 300, Start: "S3"}}, At: time.Now().Add(-time.Second)})
		r.serverDies()
		if q := r.offers(); !strings.HasPrefix(q, "Restore 2 agents? y/n (") {
			t.Errorf("R asks %q", q)
		}
	})
}

func agentTitled(t *testing.T, h *fakeHost, name string) *tree.Node {
	t.Helper()
	for _, n := range h.tree.State().Nodes {
		if n.Type == tree.NodeAgent && n.Process.TmuxSession == name {
			return n
		}
	}
	t.Fatalf("no record of %s", name)
	return nil
}
