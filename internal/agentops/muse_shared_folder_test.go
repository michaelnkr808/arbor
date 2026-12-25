package agentops

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/testkit"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const museThird = "01a286ac-1157-75e3-8603-a4c153e25493"

type museInFolder struct {
	n    *tree.Node
	row  RestartRow
	pid  int
	end  func()
	lock string
}

func folderMuse(t *testing.T, r *foldRig, data string, n *tree.Node, name, pane, id string) *museInFolder {
	t.Helper()
	pid, end := testkit.Process(t, "muse")
	start, err := claudecode.PSStart(pid)
	if err != nil {
		t.Fatal(err)
	}
	n.AgentRuntime, n.ClaudeID, n.ClaudeName, n.LiveKey, n.Kept, n.ClaudeState = museRuntime, name, name, "muse:"+name, true, "idle"
	n.ClaudeCwd = r.repo
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: r.h.server, Session: name, ID: pane, First: tracking.Proc{PID: pid, Start: start}}, At: time.Now()})
	r.h.sources["muse:"+name] = SideSource{Folder: r.repo, ListedPane: pane}
	a := &museInFolder{n: n, pid: pid, end: end, row: RestartRow{Key: "muse:" + name, Name: name, Project: "Proj", Runtime: museRuntime, State: "idle",
		ListID: name, Cwd: r.repo, TmuxName: name, Pane: pane, PID: pid, ProcStart: start}}
	if id != "" {
		a.lock = filepath.Join(museRan(t, data, r.repo, id, pid, time.Minute), ".session.lock")
	}
	return a
}

func twoMuseInTheFolder(t *testing.T) (r *foldRig, data string, a, b *museInFolder) {
	t.Helper()
	data = museHome(t)
	r = newFoldRigMode(t, rigProjectParent)
	n, err := r.h.tree.AddAgentNode(tree.RootID, "other", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	a = folderMuse(t, r, data, r.parent, "par", "%3", museSession)
	b = folderMuse(t, r, data, n, "que", "%4", museOther)
	polled(r.h, museListed("par", r.repo), museListed("que", r.repo))
	return r, data, a, b
}

func (r *foldRig) pressW(t *testing.T, a *museInFolder) {
	t.Helper()
	r.h.cursor = a.n.ID
	drain(t, r.st, r.st.PauseOrResume())
}

func TestTwoMuseCodeAgentsInOneFolderEachLearnTheSessionTheirOwnProcessHolds(t *testing.T) {
	r, _, a, b := twoMuseInTheFolder(t)
	syncTimes(r.st, 1)
	if a.n.ResumeID != museSession || b.n.ResumeID != museOther {
		t.Fatalf("learned %q and %q after one poll", a.n.ResumeID, b.n.ResumeID)
	}
	if tracking.SharedFolderRefusal(a.n) != "" || BringBackRefusal(a.n) != "" {
		t.Errorf("refused: %q %q", tracking.SharedFolderRefusal(a.n), BringBackRefusal(a.n))
	}
	for _, at := range []*museInFolder{a, b} {
		if id, why := r.st.conversationNow(at.n); id != at.n.ResumeID || why != "" {
			t.Errorf("at a use: %q %q, want %s", id, why, at.n.ResumeID)
		}
	}
}

func TestAMuseCodeAgentInASharedFolderIsLearnedInItsFirstPoll(t *testing.T) {
	r, _, a, _ := twoMuseInTheFolder(t)
	e := museListed("par", r.repo)
	e.SessionBegan = time.Time{}
	polled(r.h, e, museListed("que", r.repo))
	syncTimes(r.st, 1)
	if a.n.ResumeID != museSession {
		t.Errorf("learned %q with no start time of its tmux session yet", a.n.ResumeID)
	}
}

func TestRestartRestartsTwoMuseCodeAgentsInOneFolderEachInItsOwnSession(t *testing.T) {
	r, _, a, b := twoMuseInTheFolder(t)
	syncTimes(r.st, 1)
	r.h.restartRows = []RestartRow{a.row, b.row}
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 2 {
		t.Fatalf("items %v skipped %v", r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	got := map[string]resumeCall{}
	for _, c := range r.h.resumes {
		got[c.Name] = c
	}
	want := map[string]resumeCall{"par": {museRuntime, museSession, r.repo, "par", false}, "que": {museRuntime, museOther, r.repo, "que", false}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("resumes %v, want %v (notice %q)", got, want, r.h.notice)
	}
	if a.n.ResumeID != museSession || b.n.ResumeID != museOther {
		t.Errorf("after :restart %q %q", a.n.ResumeID, b.n.ResumeID)
	}
}

func TestWPausesAndResumesEachMuseCodeAgentOfASharedFolderAsItself(t *testing.T) {
	r, _, a, b := twoMuseInTheFolder(t)
	syncTimes(r.st, 1)
	for i, at := range []*museInFolder{b, a} {
		id := at.n.ResumeID
		r.pressW(t, at)
		if !r.st.AgentFoldOpen() {
			t.Fatalf("%s: no question: %q", at.row.Name, r.h.notice)
		}
		r.press(t, "y")
		if !at.n.Paused || at.n.ResumeID != id {
			t.Fatalf("%s: paused %v in %q: %q", at.row.Name, at.n.Paused, at.n.ResumeID, r.h.notice)
		}
		r.pressW(t, at)
		if len(r.h.resumes) != i || !strings.Contains(r.h.notice, "open in another Muse Code right now") {
			t.Fatalf("%s: resumed while its session is still open: %v %q", at.row.Name, r.h.resumes, r.h.notice)
		}
		at.end()
		r.pressW(t, at)
		if len(r.h.resumes) != i+1 || r.h.resumes[i] != (resumeCall{museRuntime, id, r.repo, at.row.Name, false}) {
			t.Fatalf("%s: resumes %v (notice %q)", at.row.Name, r.h.resumes, r.h.notice)
		}
		if at.n.Paused || at.n.ResumeID != id {
			t.Errorf("%s: record %+v", at.row.Name, at.n)
		}
	}
}

func TestMuseCodeAgentsOfASharedFolderComeBackAsThemselvesAfterAReboot(t *testing.T) {
	r, _, a, b := twoMuseInTheFolder(t)
	syncTimes(r.st, 1)
	a.end()
	b.end()
	r.h.running, r.h.server = map[int]string{}, "srv-2"
	polled(r.h)
	syncTimes(r.st, 3)
	for at, id := range map[*museInFolder]string{a: museSession, b: museOther} {
		if !at.n.StoppedByRestart || at.n.Status == tree.StatusKilled {
			t.Fatalf("%s: record %+v", at.row.Name, at.n)
		}
		it, why := r.st.restoreItemFor(at.n)
		if why != "" || it.Spec.Runtime != museRuntime || it.Spec.ID != id || it.Spec.Dir != r.repo || it.Spec.NoConversation {
			t.Errorf("%s: %q %+v", at.row.Name, why, it.Spec)
		}
	}
}

func TestAMuseCodeAgentOfASharedFolderThatOpenedAnotherSessionIsFollowedToIt(t *testing.T) {
	r, data, a, b := twoMuseInTheFolder(t)
	syncTimes(r.st, 1)
	if err := os.WriteFile(a.lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	museRan(t, data, r.repo, museThird, a.pid, 2*time.Minute)
	if id, why := r.st.conversationNow(a.n); id != museThird || why != "" {
		t.Errorf("before a poll: %q %q", id, why)
	}
	syncTimes(r.st, 1)
	if a.n.ResumeID != museThird || b.n.ResumeID != museOther {
		t.Errorf("learned %q and %q", a.n.ResumeID, b.n.ResumeID)
	}
}

func TestArborNeverGuessesTheSessionOfAMuseCodeAgentInASharedFolder(t *testing.T) {
	put := func(t *testing.T, path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		do   func(t *testing.T, r *foldRig, data string, a, b *museInFolder)
		want string
	}{
		"its lock is gone": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			if err := os.Remove(a.lock); err != nil {
				t.Fatal(err)
			}
		}, "no session lock of Muse Code's names its process"},
		"its lock is older than its process": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			old := time.Now().Add(-time.Hour)
			if err := os.Chtimes(a.lock, old, old); err != nil {
				t.Fatal(err)
			}
		}, "no session lock of Muse Code's names its process"},
		"its lock names another process": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			museRan(t, data, r.repo, museSession, b.pid, time.Minute)
		}, "no session lock of Muse Code's names its process"},
		"two sessions fit": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			museRan(t, data, r.repo, museThird, a.pid, time.Minute)
		}, "more than one session lock of Muse Code's names its process"},
		"its session is another folder's": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			museRan(t, data, t.TempDir(), museSession, a.pid, time.Minute)
		}, "the session its process has open is not one of this agent's folder"},
		"a lock can't be read": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			put(t, b.lock, strings.Repeat("x", 1000))
		}, "it couldn't read Muse Code's session locks"},
		"its process ended": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) { a.end() }, "its process is not running"},
	} {
		t.Run(name, func(t *testing.T) {
			r, data, a, b := twoMuseInTheFolder(t)
			c.do(t, r, data, a, b)
			syncTimes(r.st, 1)
			if a.n.ResumeID != "" {
				t.Errorf("learned %q", a.n.ResumeID)
			}
			a.n.ResumeID = museSession
			r.pressW(t, a)
			if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Arbor can't tell which Muse Code session is this agent's: "+c.want) {
				t.Errorf("w: open %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
			}
			run := r.st.planRestart([]RestartRow{a.row})
			if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, c.want) {
				t.Errorf(":restart: %v %v", run.Items, run.Skipped)
			}
			if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 {
				t.Errorf("stops %v resumes %v", r.h.stopCalls, r.h.resumes)
			}
		})
	}
}

func TestAStoppedMuseCodeAgentIsNotBroughtBackInASessionThatMayBeAnothers(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(t *testing.T, r *foldRig, data string, a, b *museInFolder)
		want string
	}{
		"another agent's record has it too": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			b.n.ResumeID = museSession
		}, "another agent's record has session " + museSession + " too"},
		"its last process left another lock": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			museRan(t, data, r.repo, museThird, a.pid, time.Minute)
		}, "its last process had session " + museThird + " open, and its record names " + museSession},
		"another Muse Code has it open": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			museRan(t, data, r.repo, museSession, b.pid, time.Minute)
		}, "open in another Muse Code right now"},
		"it is another folder's now": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			museRan(t, data, t.TempDir(), museSession, 0, time.Minute)
		}, "can't find Muse Code's session " + museSession},
	} {
		t.Run(name, func(t *testing.T) {
			r, data, a, b := twoMuseInTheFolder(t)
			syncTimes(r.st, 1)
			a.end()
			a.n.StoppedByRestart = true
			c.do(t, r, data, a, b)
			drain(t, r.st, r.st.restoreOne(a.n))
			if len(r.h.restores) != 0 || !a.n.StoppedByRestart || !strings.Contains(r.h.notice, c.want) {
				t.Errorf("R: restores %+v notice %q", r.h.restores, r.h.notice)
			}
			a.n.StoppedByRestart, a.n.Paused = false, true
			r.pressW(t, a)
			if len(r.h.resumes) != 0 || !a.n.Paused || !strings.Contains(r.h.notice, c.want) {
				t.Errorf("w: resumes %v notice %q", r.h.resumes, r.h.notice)
			}
		})
	}
}

func TestAPauseCutOffLeavesAMuseCodeAgentOfASharedFolderItsSession(t *testing.T) {
	r, _, a, _ := twoMuseInTheFolder(t)
	r.pressW(t, a)
	if !r.st.AgentFoldOpen() || a.n.ResumeID != "" {
		t.Fatalf("open %v session %q notice %q", r.st.AgentFoldOpen(), a.n.ResumeID, r.h.notice)
	}
	_ = r.st.ConfirmKey(keyOf("y"))
	if a.n.ResumeID != museSession {
		t.Fatalf("the stop begins with session %q on its record", a.n.ResumeID)
	}
	a.end()
	if says, took := r.st.stopWentThrough(a.n, stopNote{For: stopToPause}); !took || !a.n.Paused {
		t.Fatalf("took %v %q, record %+v", took, says, a.n)
	}
	if id, why := r.st.conversationNow(a.n); id != museSession || why != "" {
		t.Errorf("w brings back %q %q", id, why)
	}
}

func TestAPauseTakesTheSessionAMuseCodeAgentIsInWhenYouSayYes(t *testing.T) {
	r, data, a, _ := twoMuseInTheFolder(t)
	syncTimes(r.st, 1)
	r.pressW(t, a)
	if err := os.WriteFile(a.lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	museRan(t, data, r.repo, museThird, a.pid, 2*time.Minute)
	r.press(t, "y")
	if !a.n.Paused || a.n.ResumeID != museThird {
		t.Errorf("paused %v in %q (notice %q)", a.n.Paused, a.n.ResumeID, r.h.notice)
	}
}

func TestAMuseCodeAgentOfASharedFolderWithNoKnownSessionEndsWithAReboot(t *testing.T) {
	r, _, a, b := twoMuseInTheFolder(t)
	if err := os.Remove(a.lock); err != nil {
		t.Fatal(err)
	}
	syncTimes(r.st, 1)
	a.end()
	b.end()
	r.h.running, r.h.server = map[int]string{}, "srv-2"
	polled(r.h)
	syncTimes(r.st, 3)
	if a.n.StoppedByRestart || !b.n.StoppedByRestart {
		t.Errorf("stopped by restart: %v and %v", a.n.StoppedByRestart, b.n.StoppedByRestart)
	}
}
