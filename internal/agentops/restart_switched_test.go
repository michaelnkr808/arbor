package agentops

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func (a *museInFolder) opens(t *testing.T, r *foldRig, data, id string) {
	t.Helper()
	if err := os.WriteFile(a.lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	museRan(t, data, r.repo, id, a.pid, 2*time.Minute)
}

func TestRestartTakesTheSessionAMuseCodeAgentIsInWhenYouSayYes(t *testing.T) {
	for name, c := range map[string]struct {
		begin  func(st *State, project string) tea.Cmd
		polled bool
	}{
		":restart":                           {func(st *State, _ string) tea.Cmd { return st.beginRestartAll(false) }, false},
		":restart after a poll":              {func(st *State, _ string) tea.Cmd { return st.beginRestartAll(false) }, true},
		":restart of a project":              {func(st *State, p string) tea.Cmd { return st.beginRestartProject(p, "Proj", false) }, false},
		":restart of a project after a poll": {func(st *State, p string) tea.Cmd { return st.beginRestartProject(p, "Proj", false) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			r, data, a, b := twoMuseInTheFolder(t)
			syncTimes(r.st, 1)
			project := r.h.Project().ID
			a.row.ProjectID, b.row.ProjectID = project, project
			r.h.polled, r.h.restartRows = true, []RestartRow{a.row, b.row}
			drain(t, r.st, c.begin(r.st, project))
			a.opens(t, r, data, museThird)
			if c.polled {
				syncTimes(r.st, 1)
			}
			r.press(t, "y")
			want := []resumeCall{{museRuntime, museThird, r.repo, "par", false}, {museRuntime, museOther, r.repo, "que", false}}
			if !reflect.DeepEqual(r.h.resumes, want) {
				t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
			}
			if a.n.ResumeID != museThird || b.n.ResumeID != museOther {
				t.Errorf("records %q and %q", a.n.ResumeID, b.n.ResumeID)
			}
		})
	}
}

func TestAnAgentThatSwitchedWhileAnotherWasRestartedKeepsItsNewSession(t *testing.T) {
	r, data, a, b := twoMuseInTheFolder(t)
	syncTimes(r.st, 1)
	r.h.restartRows = []RestartRow{a.row, b.row}
	r.beginRestart(t)
	r.h.duringStart = func() {
		r.h.duringStart = nil
		b.opens(t, r, data, museThird)
	}
	r.press(t, "y")
	if len(r.h.resumes) != 2 || r.h.resumes[1].Name != "que" || r.h.resumes[1].ID != museThird || b.n.ResumeID != museThird {
		t.Errorf("resumes %v, record %q", r.h.resumes, b.n.ResumeID)
	}
}

func TestRestartStopsNothingWhenTheSessionAtTheStopIsUnclearOrAnothers(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(t *testing.T, r *foldRig, data string, a, b *museInFolder)
		want string
	}{
		"two sessions fit": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			museRan(t, data, r.repo, museThird, a.pid, 2*time.Minute)
		}, "more than one session lock"},
		"its lock is gone": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			if err := os.Remove(a.lock); err != nil {
				t.Fatal(err)
			}
		}, "no session lock"},
		"it opened the session another agent's record has": {func(t *testing.T, r *foldRig, data string, a, b *museInFolder) {
			b.end()
			b.n.Paused = true
			a.opens(t, r, data, museOther)
		}, "another agent's record has session " + museOther + " too"},
	} {
		t.Run(name, func(t *testing.T) {
			r, data, a, b := twoMuseInTheFolder(t)
			syncTimes(r.st, 1)
			r.h.restartRows = []RestartRow{a.row}
			r.beginRestart(t)
			c.do(t, r, data, a, b)
			r.press(t, "y")
			if len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 || a.n.Paused || a.n.ResumeID != museSession {
				t.Errorf("stops %v resumes %v record %+v", r.h.stopCalls, r.h.resumes, a.n)
			}
			if !strings.Contains(r.h.notice, "Arbor can't tell") {
				t.Errorf("notice %q, want %q", r.h.notice, c.want)
			}
			if _, why := r.st.conversationNow(a.n); !strings.Contains(why, c.want) {
				t.Errorf("why %q, want %q", why, c.want)
			}
		})
	}
}

func TestRestartTakesTheConversationACodexAgentReportedSinceTheQuestion(t *testing.T) {
	r, home, a, b, rows := twoInTheFolder(t)
	codexThread(t, home, reportedC, r.repo, 3*time.Minute)
	r.h.restartRows = rows
	r.beginRestart(t)
	turnDone(t, r, a, reportedC)
	r.press(t, "y")
	if len(r.h.resumes) != 2 || r.h.resumes[0].ID != reportedC || r.h.resumes[1].ID != reportedB {
		t.Errorf("resumes %v (notice %q)", r.h.resumes, r.h.notice)
	}
	if a.ResumeID != reportedC || b.ResumeID != reportedB {
		t.Errorf("records %q and %q", a.ResumeID, b.ResumeID)
	}
}

func TestAPauseTakesTheConversationACodexAgentReportedSinceTheQuestion(t *testing.T) {
	r, home, a, _, _ := twoInTheFolder(t)
	codexThread(t, home, reportedC, r.repo, 3*time.Minute)
	r.h.cursor = a.ID
	drain(t, r.st, r.st.PauseOrResume())
	turnDone(t, r, a, reportedC)
	r.press(t, "y")
	if !a.Paused || a.ResumeID != reportedC {
		t.Errorf("paused %v in %q (notice %q)", a.Paused, a.ResumeID, r.h.notice)
	}
}

func TestRestartTakesTheConversationAClaudeCodeAgentIsListedInAtTheStop(t *testing.T) {
	for _, saved := range []bool{true, false} {
		r := newFoldRig(t, true)
		r.h.restartRows = []RestartRow{ownRestartRow(r)}
		r.beginRestart(t)
		r.h.restartRows[0].SessionID = "sess-C2"
		was := conversationSaved
		conversationSaved = func(id, _ string) bool { return saved || id != "sess-C2" }
		r.press(t, "y")
		conversationSaved = was
		if saved && (len(r.h.resumes) != 1 || r.h.resumes[0] != (resumeCall{tree.RuntimeClaude, "sess-C2", r.cwt, "add-b", false}) || r.child.ResumeID != "sess-C2") {
			t.Errorf("resumes %v, record %q (notice %q)", r.h.resumes, r.child.ResumeID, r.h.notice)
		}
		if !saved && (len(r.h.stopCalls) != 0 || len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, "no saved transcript yet")) {
			t.Errorf("stops %v resumes %v notice %q", r.h.stopCalls, r.h.resumes, r.h.notice)
		}
	}
}

func TestALockThatCantBeReadStopsOnlyAnAgentItCouldBelongTo(t *testing.T) {
	r, data, a, _ := twoMuseInTheFolder(t)
	bad := museRan(t, data, t.TempDir(), museThird, 0, time.Minute) + "/.session.lock"
	if err := os.WriteFile(bad, []byte(strings.Repeat("x", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(bad, old, old); err != nil {
		t.Fatal(err)
	}
	syncTimes(r.st, 1)
	if id, why := r.st.conversationNow(a.n); a.n.ResumeID != museSession || id != museSession || why != "" {
		t.Errorf("learned %q, now %q %q", a.n.ResumeID, id, why)
	}
}
