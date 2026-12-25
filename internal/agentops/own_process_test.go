package agentops

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/openfiles"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const reportedD = "0199a2b3-c4d5-7e6f-8a9b-00000000000d"

type codexLocks struct {
	home  string
	procs []openfiles.Proc
}

func noCodexProcesses(t *testing.T, home string) *codexLocks {
	t.Helper()
	l := &codexLocks{home: home}
	was := codexProcesses
	codexProcesses = func() ([]openfiles.Proc, error) { return l.procs, nil }
	t.Cleanup(func() { codexProcesses = was })
	return l
}

func (l *codexLocks) open(t *testing.T, pid int, at time.Time, ids ...string) {
	t.Helper()
	l.procs = slices.DeleteFunc(l.procs, func(p openfiles.Proc) bool { return p.PPID == pid })
	p := openfiles.Proc{PID: pid + 1, PPID: pid}
	for _, id := range ids {
		path := filepath.Join(l.home, "thread-writer-locks", id+".lock")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil {
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, at, at); err != nil {
				t.Fatal(err)
			}
		}
		p.Open = append(p.Open, path)
	}
	l.procs = append(l.procs, p)
}

func (l *codexLocks) opens(t *testing.T, pid int, ids ...string) {
	t.Helper()
	l.open(t, pid, time.Now(), ids...)
}

func (r *foldRig) wOn(t *testing.T, n *tree.Node) {
	t.Helper()
	r.h.cursor = n.ID
	drain(t, r.st, r.st.PauseOrResume())
}

func TestWBringsBackTheCodexConversationItsOwnProcessHasOpenBeforeATurnEndsThere(t *testing.T) {
	for name, began := range map[string]time.Duration{"after /new": 5 * time.Minute, "after /resume of an older one": -time.Hour} {
		t.Run(name, func(t *testing.T) {
			r, home, a, b, rows := twoInTheFolder(t)
			l := noCodexProcesses(t, home)
			codexThread(t, home, reportedC, r.repo, began)
			l.open(t, 300, time.Now(), reportedC)
			l.open(t, 400, time.Now(), reportedB)
			if run := r.st.planRestart(rows); len(run.Items) != 2 || run.Items[0].Row.SessionID != reportedC || run.Items[1].Row.SessionID != reportedB {
				t.Errorf(":restart: items %+v skipped %v", run.Items, run.Skipped)
			}
			r.wOn(t, a)
			r.press(t, "y")
			if !a.Paused || a.ResumeID != reportedC {
				t.Fatalf("paused %v in %q: %q", a.Paused, a.ResumeID, r.h.notice)
			}
			l.procs = nil
			r.wOn(t, a)
			if len(r.h.resumes) != 1 || r.h.resumes[0].ID != reportedC {
				t.Fatalf("resumes %v (notice %q)", r.h.resumes, r.h.notice)
			}
			if a.ResumeID != reportedC || !a.ResumeReported || a.ResumeSince != "" || b.ResumeID != reportedB {
				t.Errorf("records %+v %+v", a, b)
			}
		})
	}
}

func TestACodexAgentBetweenTwoConversationsIsLeftRunningWithTheWayOut(t *testing.T) {
	r, home, a, _, _ := twoInTheFolder(t)
	l := noCodexProcesses(t, home)
	l.open(t, 300, time.Now().Add(-time.Hour), reportedA)
	l.open(t, 300, time.Now().Add(time.Minute), reportedA, reportedC)
	r.wOn(t, a)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, reportedC) || !strings.Contains(r.h.notice, "try again in a minute") {
		t.Errorf("just after /new: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	l.open(t, 300, time.Now(), reportedC)
	r.wOn(t, a)
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "no message yet") || !strings.Contains(r.h.notice, "/resume") {
		t.Errorf("in an empty one: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	l.open(t, 300, time.Now(), reportedA)
	r.wOn(t, a)
	if !r.st.AgentFoldOpen() {
		t.Errorf("back in its own: %q", r.h.notice)
	}
}

func TestACodexAgentThatWentBackWithinTheMinuteIsNotBroughtBackInTheOneItLeft(t *testing.T) {
	r, home, a, _, _ := twoInTheFolder(t)
	l := noCodexProcesses(t, home)
	turnDone(t, r, a, reportedC)
	codexThread(t, home, reportedC, r.repo, time.Since(sessionBegan)+time.Minute)
	l.opens(t, 300, reportedA, reportedC)
	r.wOn(t, a)
	if r.st.AgentFoldOpen() || a.Paused || !strings.Contains(r.h.notice, "try again in a minute") {
		t.Fatalf("both open: question %v paused %v notice %q", r.st.AgentFoldOpen(), a.Paused, r.h.notice)
	}
	l.opens(t, 300, reportedA)
	r.wOn(t, a)
	r.press(t, "y")
	if !a.Paused || a.ResumeID != reportedA {
		t.Errorf("a minute later: paused %v in %q: %q", a.Paused, a.ResumeID, r.h.notice)
	}
}

func TestWhatOtherCodexAgentsDoInTheFolderNeverRefusesAnIdleOne(t *testing.T) {
	for name, other := range map[string]func(t *testing.T, r *foldRig, b *tree.Node){
		"in its first turn": func(t *testing.T, r *foldRig, b *tree.Node) {
			b.ResumeID, b.ResumeReported = "", false
		},
		"moved on after /new": func(t *testing.T, r *foldRig, b *tree.Node) {
			turnDone(t, r, b, reportedC)
			turnDone(t, r, b, reportedD)
			syncTimes(r.st, 1)
		},
		"ended": func(t *testing.T, r *foldRig, b *tree.Node) {
			b.ResumeID, b.Status, b.EndedByYou = reportedC, tree.StatusKilled, true
		},
		"closed": func(t *testing.T, r *foldRig, b *tree.Node) {
			b.PrevResumeIDs, b.ResumeID = append(b.PrevResumeIDs, reportedC), reportedD
		},
	} {
		for _, readable := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				r, home, a, b, rows := twoInTheFolder(t)
				l := noCodexProcesses(t, home)
				if readable {
					l.open(t, 300, time.Now().Add(-time.Hour), reportedA)
					l.open(t, 400, time.Now().Add(time.Minute), reportedC, reportedD)
				}
				codexThread(t, home, reportedC, r.repo, time.Since(sessionBegan)+time.Minute)
				codexThread(t, home, reportedD, r.repo, time.Since(sessionBegan)+2*time.Minute)
				other(t, r, b)
				if run := r.st.planRestart(rows[:1]); len(run.Items) != 1 || run.Items[0].Row.SessionID != reportedA {
					t.Errorf("locks read %v, :restart: items %+v skipped %v", readable, run.Items, run.Skipped)
				}
				r.wOn(t, a)
				if !r.st.AgentFoldOpen() {
					t.Errorf("locks read %v, w: %q", readable, r.h.notice)
				}
			})
		}
	}
}

func TestWBringsBackTheMuseCodeSessionItsLockNamesInItsOwnWorktree(t *testing.T) {
	r, data, a, _ := twoMuseInTheFolder(t)
	a.n.WorktreePath, a.n.ClaudeCwd = r.cwt, r.cwt
	a.n.WorktreeBranch, a.n.BaseBranch, a.n.ForkPoint = r.child.WorktreeBranch, r.child.BaseBranch, r.child.ForkPoint
	r.child.WorktreePath, r.child.ParentAgentID, r.child.Status = "", "", tree.StatusKilled
	r.h.sources["muse:par"] = SideSource{Folder: r.cwt, ListedPane: "%3"}
	a.row.Cwd = r.cwt
	if err := os.Remove(a.lock); err != nil {
		t.Fatal(err)
	}
	old := museRan(t, data, r.cwt, museSession, a.pid, time.Minute)
	polled(r.h, museListed("par", r.cwt))
	a.n.ResumeID = museSession
	if id, why := r.st.conversationNow(a.n); id != museSession || why != "" {
		t.Fatalf("before /new: %q %q", id, why)
	}
	if err := os.WriteFile(filepath.Join(old, ".session.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	museRan(t, data, r.cwt, museThird, a.pid, 2*time.Minute)
	if run := r.st.planRestart([]RestartRow{a.row}); len(run.Items) != 1 || run.Items[0].Row.SessionID != museThird {
		t.Errorf(":restart: items %+v skipped %v", run.Items, run.Skipped)
	}
	r.pressW(t, a)
	r.press(t, "y")
	if !a.n.Paused || a.n.ResumeID != museThird {
		t.Fatalf("paused %v in %q: %q", a.n.Paused, a.n.ResumeID, r.h.notice)
	}
	a.end()
	r.pressW(t, a)
	if len(r.h.resumes) != 1 || r.h.resumes[0].ID != museThird {
		t.Errorf("resumes %v (notice %q)", r.h.resumes, r.h.notice)
	}
}

func TestAPollFollowsTheMuseCodeLockInItsOwnWorktree(t *testing.T) {
	r, data, a, _ := twoMuseInTheFolder(t)
	a.n.WorktreePath, a.n.ClaudeCwd, a.n.ResumeID = r.cwt, r.cwt, museSession
	r.child.WorktreePath, r.child.Status = "", tree.StatusKilled
	if err := os.WriteFile(a.lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	museRan(t, data, r.cwt, museThird, a.pid, 2*time.Minute)
	polled(r.h, museListed("par", r.cwt))
	syncTimes(r.st, 1)
	if a.n.ResumeID != museThird {
		t.Errorf("record %q", a.n.ResumeID)
	}
}

func TestAMuseCodeAgentInItsOwnWorktreeWithTwoLocksIsLeftRunning(t *testing.T) {
	r, data, a, _ := twoMuseInTheFolder(t)
	a.n.WorktreePath, a.n.ClaudeCwd, a.n.ResumeID = r.cwt, r.cwt, museSession
	r.child.WorktreePath, r.child.Status = "", tree.StatusKilled
	r.h.sources["muse:par"] = SideSource{Folder: r.cwt, ListedPane: "%3"}
	if err := os.RemoveAll(filepath.Dir(a.lock)); err != nil {
		t.Fatal(err)
	}
	museRan(t, data, r.cwt, museSession, a.pid, time.Minute)
	old := museRan(t, data, r.cwt, museThird, a.pid, 2*time.Minute)
	if id, why := r.st.conversationNow(a.n); id != "" || !strings.Contains(why, "2 sessions open") || !strings.Contains(why, "muse resume") {
		t.Errorf("two locks: %q %q", id, why)
	}
	if err := os.WriteFile(filepath.Join(old, ".session.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if id, why := r.st.conversationNow(a.n); id != museSession || why != "" {
		t.Errorf("one lock again: %q %q", id, why)
	}
}

type pastHost struct {
	*quittingHost
	id   string
	past []string
}

func (h *pastHost) ShownSession(_ context.Context, _ *tree.Node, _ string, _, past []string) (id, why string) {
	h.past = past
	return h.id, ""
}

func TestASessionTheAgentLeftIsNoPastOneAndOneCloseEndedIs(t *testing.T) {
	eachNamed(t, func(t *testing.T, r *foldRig, h *showingHost, k programs.Kind, own, other string) {
		n, closed := r.child, namedID(t, k)
		n.PrevResumeIDs = []string{closed}
		p := &pastHost{quittingHost: h.quittingHost, id: other}
		r.st.host = p
		moveTo(n, other)
		if id, why := r.st.conversationNow(n); id != other || why != "" {
			t.Fatalf("%q %q", id, why)
		}
		if !slices.Contains(p.past, closed) || slices.Contains(p.past, own) || !slices.Contains(n.PrevResumeIDs, own) {
			t.Errorf("past %v, before it %v", p.past, n.PrevResumeIDs)
		}
		moveTo(n, own)
		if !slices.Equal(n.LeftResumeIDs, []string{other}) {
			t.Errorf("back in the first: left %v", n.LeftResumeIDs)
		}
	})
}

type folderAgent struct {
	n   *tree.Node
	row RestartRow
	id  string
}

func leadAndHelpers(t *testing.T, k programs.Kind) (*foldRig, []folderAgent) {
	t.Helper()
	data, home := museHome(t), codexHome(t)
	r := newFoldRigMode(t, rigProjectParent)
	r.child.Status, r.child.EndedByYou = tree.StatusKilled, true
	r.h.sources = map[string]SideSource{}
	l := noCodexProcesses(t, home)
	if k.Learns(programs.ConversationNamed) {
		r.st.host = &sameSession{quittingHost: &quittingHost{fakeHost: r.h}}
	}
	var agents []folderAgent
	var entries []AgentEntry
	for i, name := range []string{"lead", "one", "two", "three"} {
		n := r.parent
		if i > 0 {
			var err error
			if n, err = r.h.tree.AddAgentNode(tree.RootID, name, tree.NodeAgent, ""); err != nil {
				t.Fatal(err)
			}
		}
		pane, pid := "%"+string(rune('3'+i)), 300+100*i
		id := "0199a2b3-c4d5-7e6f-8a9b-0000000000a" + string(rune('0'+i))
		var row RestartRow
		switch {
		case k.Learns(programs.ConversationHeld):
			m := folderMuse(t, r, data, n, name, pane, id)
			row = m.row
			entries = append(entries, museListed(name, r.repo))
		case k.Learns(programs.ConversationReported):
			row = folderCodex(t, r, n, name, pane, pid)
			reportingStart(t, r, n)
			codexThread(t, home, id, r.repo, time.Since(sessionBegan)+time.Duration(i)*time.Minute)
			turnDone(t, r, n, id)
			l.open(t, pid, time.Now().Add(-time.Hour), id)
			entries = append(entries, codexListed(name, r.repo))
		default:
			row = folderCodex(t, r, n, name, pane, pid)
			delete(r.h.sources, n.LiveKey)
			n.AgentRuntime, n.LiveKey = k.Runtime, k.RowKey(name)
			if k.IsClaudeCode() {
				n.LiveKey = "claude:" + name
			}
			if k.Learns(programs.ConversationNamed) {
				id = namedID(t, k)
			}
			n.ResumeID = id
			row.Key, row.Runtime = n.LiveKey, k.Runtime
			if k.IsClaudeCode() {
				row.SessionID = id
			}
			r.h.sources[n.LiveKey] = SideSource{Folder: r.repo, ListedPane: pane, Fork: id}
		}
		agents = append(agents, folderAgent{n: n, row: row, id: id})
	}
	if len(entries) > 0 {
		polled(r.h, entries...)
		syncTimes(r.st, 1)
	}
	r.h.polled = true
	for _, a := range agents {
		r.h.restartRows = append(r.h.restartRows, a.row)
	}
	return r, agents
}

func TestALeadAndThreeHelpersInOneFolderAreAllRestartedAndClosed(t *testing.T) {
	for _, k := range programs.All() {
		t.Run(k.ID, func(t *testing.T) {
			r, agents := leadAndHelpers(t, k)
			known := !k.IsAntigravity()
			for _, a := range agents {
				if why := r.st.RestartRefusal(a.row.Key); known && why != "" || !known && why != agySharedWords {
					t.Errorf(":close %s: %q", a.row.Name, why)
				}
				if _, id, why := r.st.RowConversation(a.row.Key); known && (id != a.id || why != "") {
					t.Errorf(":close names %q for %s, %q, want %q", id, a.row.Name, why, a.id)
				}
			}
			if !known {
				return
			}
			r.beginRestart(t)
			if run := r.st.fold.Restart; len(run.Items) != 4 || len(run.Skipped) != 0 {
				t.Fatalf("items %+v skipped %v", run.Items, run.Skipped)
			}
			r.press(t, "y")
			got := map[string]string{}
			for _, c := range r.h.resumes {
				got[c.Name] = c.ID
			}
			for _, a := range agents {
				if got[a.row.TmuxName] != a.id {
					t.Errorf("%s came back in %q, want %q (notice %q)", a.row.Name, got[a.row.TmuxName], a.id, r.h.notice)
				}
			}
		})
	}
}
