package agentops

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/musecli"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	museSession = "01a286a5-e6bd-7522-90f9-08f98ffb5131"
	museOther   = "01a286a7-2293-7762-b920-4b09f3b98ce6"
)

var museRuntime = programs.ByID(programs.IDMuse).Runtime

func museHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	return filepath.Join(home, ".local", "share", "muse")
}

func museRan(t *testing.T, data, dir, id string, pid int, after time.Duration) string {
	t.Helper()
	at := sessionBegan.Add(after)
	sdir := filepath.Join(data, "sessions", at.Format("2006"), at.Format("01"), at.Format("02"), id)
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		t.Fatal(err)
	}
	head := `{"payload":{"kind":"metadata","record":{"workspace_root":"` + dir + `"}}}` + "\n"
	lock := ""
	if pid > 0 {
		lock = "pid=" + strconv.Itoa(pid) + "\nhost=" + musecli.Host() + "\n"
	}
	for name, body := range map[string]string{"session.jsonl": head, ".session.lock": lock} {
		if err := os.WriteFile(filepath.Join(sdir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return sdir
}

func museChild(r *foldRig) {
	r.child.AgentRuntime = museRuntime
	r.child.ClaudeID, r.child.LiveKey = "add-b", "muse:add-b"
	r.h.sources = map[string]SideSource{"muse:add-b": {Folder: r.cwt, ListedPane: "%5"}}
}

func museListed(name, dir string) AgentEntry {
	return AgentEntry{Key: "muse:" + name, Runtime: museRuntime, ID: name, Name: name, State: "idle", TmuxName: name, Worktree: dir, SessionBegan: sessionBegan}
}

func museRestartRow(r *foldRig) RestartRow {
	return RestartRow{Key: "muse:add-b", Name: "add-b", Project: "Proj", Runtime: museRuntime, State: "idle",
		ListID: "add-b", Cwd: r.cwt, TmuxName: "add-b", Pane: "%5"}
}

func TestAMuseCodeAgentInItsOwnWorktreeLearnsTheSessionItsOwnProcessHolds(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	museRan(t, data, r.cwt, museOther, 999999, time.Minute)
	polled(r.h, museListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	if r.child.ResumeID != "" {
		t.Fatalf("learned %q, the session of another process", r.child.ResumeID)
	}
	museRan(t, data, r.cwt, museSession, 4242, time.Minute)
	syncTimes(r.st, 1)
	if r.child.ResumeID != museSession {
		t.Fatalf("session %q, want %s", r.child.ResumeID, museSession)
	}
	if id, why := r.st.conversationNow(r.child); id != museSession || why != "" {
		t.Errorf("at a use: %q %q", id, why)
	}
}

func TestWPausesAndResumesAMuseCodeAgentInTheSameSession(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	museRan(t, data, r.cwt, museSession, 4242, time.Minute)
	polled(r.h, museListed("add-b", r.cwt))
	syncTimes(r.st, 1)
	r.paused(t)
	if n := r.h.tree.Get(r.child.ID); n.ResumeID != museSession {
		t.Fatalf("paused with session %q", n.ResumeID)
	}
	r.pause(t)
	if want := []resumeCall{{museRuntime, museSession, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
}

func TestRestartRestartsAMuseCodeAgentInItsOwnSessionAndRefusesAnUnknownOne(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	run := r.st.planRestart([]RestartRow{museRestartRow(r)})
	if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, "Arbor doesn't know which Muse Code session it is in") {
		t.Errorf("unknown: items %v skipped %v", run.Items, run.Skipped)
	}
	r.child.ResumeID = museSession
	run = r.st.planRestart([]RestartRow{museRestartRow(r)})
	if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, "can't find Muse Code's session "+museSession) {
		t.Errorf("a session Muse Code no longer keeps: items %v skipped %v", run.Items, run.Skipped)
	}
	museRan(t, data, r.cwt, museSession, 4242, time.Minute)
	r.h.restartRows = []RestartRow{museRestartRow(r)}
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 1 {
		t.Fatalf("items %v skipped %v", r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	if want := []string{"add-b %5 4242"}; !reflect.DeepEqual(r.h.stopCalls, want) {
		t.Errorf("stops %v, want %v", r.h.stopCalls, want)
	}
	if want := []resumeCall{{museRuntime, museSession, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
}

func TestAMuseCodeAgentStoppedByARestartIsBroughtBackWithItsModel(t *testing.T) {
	data := museHome(t)
	r := newFoldRig(t, true)
	museChild(r)
	museRan(t, data, r.cwt, museSession, 0, time.Minute)
	r.child.ResumeID, r.child.AgentModel, r.child.AgentEffort = museSession, "muse-large", "high"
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
	if why != "" || it.Spec.Runtime != museRuntime || it.Spec.ID != museSession || it.Spec.Dir != r.cwt || it.Spec.Model != "muse-large" || it.Spec.Effort != "high" {
		t.Errorf("restore %q %+v", why, it.Spec)
	}
}
