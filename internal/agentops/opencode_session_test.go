package agentops

import (
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/tree"
)

const (
	ocSession = "ses_0mNAf4wUvYcnSABl0QWj1jFsIh"
	ocUnknown = "Arbor doesn't know which OpenCode session it is in"
)

var ocQuit = programs.ByRuntime("opencode").Quit()

func ocChild(r *foldRig) *quittingHost {
	r.child.AgentRuntime, r.child.ResumeID = "opencode", ocSession
	r.child.ClaudeID, r.child.LiveKey = "add-b", "opencode:add-b"
	r.h.sources = map[string]SideSource{"opencode:add-b": {Folder: r.cwt, ListedPane: "%5"}}
	q := &quittingHost{fakeHost: r.h}
	r.st.host = q
	return q
}

func ocRestartRow(r *foldRig) RestartRow {
	return RestartRow{Key: "opencode:add-b", Name: "add-b", Project: "Proj", Runtime: "opencode", State: "idle",
		ListID: "add-b", Cwd: r.cwt, TmuxName: "add-b", Pane: "%5"}
}

func TestWPausesAnOpenCodeAgentWithItsOwnExitAndResumesTheSessionArborNamed(t *testing.T) {
	r := newFoldRig(t, true)
	q := ocChild(r)
	r.paused(t)
	if want := []quitCall{{"add-b", "%5", 4242, ocQuit}}; !reflect.DeepEqual(q.quits, want) || len(r.h.stopCalls) != 0 {
		t.Fatalf("quits %v, stops %v", q.quits, r.h.stopCalls)
	}
	if n := r.h.tree.Get(r.child.ID); n.ResumeID != ocSession {
		t.Fatalf("paused with session %q", n.ResumeID)
	}
	r.pause(t)
	if want := []resumeCall{{"opencode", ocSession, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused || n.ResumeID != ocSession {
		t.Errorf("record after the resume %+v", n)
	}
}

func TestWPausesAnOpenCodeAgentThatIgnoresItsExitByEndingItsPane(t *testing.T) {
	r := newFoldRig(t, true)
	q := ocChild(r)
	q.stays = true
	r.paused(t)
	if len(q.quits) != 1 || r.h.tree.Get(r.child.ID).ResumeID != ocSession {
		t.Errorf("quits %v, record %+v", q.quits, r.h.tree.Get(r.child.ID))
	}
}

func TestRestartRestartsAnOpenCodeAgentInTheSessionArborNamed(t *testing.T) {
	r := newFoldRig(t, true)
	q := ocChild(r)
	r.h.restartRows = []RestartRow{ocRestartRow(r)}
	r.beginRestart(t)
	if len(r.st.fold.Restart.Items) != 1 {
		t.Fatalf("items %v skipped %v", r.st.fold.Restart.Items, r.st.fold.Restart.Skipped)
	}
	r.press(t, "y")
	if want := []quitCall{{"add-b", "%5", 4242, ocQuit}}; !reflect.DeepEqual(q.quits, want) || len(r.h.stopCalls) != 0 {
		t.Errorf("quits %v, stops %v", q.quits, r.h.stopCalls)
	}
	if want := []resumeCall{{"opencode", ocSession, r.cwt, "add-b", false}}; !reflect.DeepEqual(r.h.resumes, want) {
		t.Errorf("resumes %v, want %v (notice %q)", r.h.resumes, want, r.h.notice)
	}
	if n := r.h.tree.Get(r.child.ID); n.Paused || n.ResumeID != ocSession {
		t.Errorf("record after the restart %+v", n)
	}
}

func TestRestartRefusesAnOpenCodeAgentInASessionArborDidNotName(t *testing.T) {
	for _, id := range []string{"", "conv-a", "ses_short"} {
		r := newFoldRig(t, true)
		q := ocChild(r)
		r.child.ResumeID = id
		run := r.st.planRestart([]RestartRow{ocRestartRow(r)})
		if len(run.Items) != 0 || len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, ocUnknown) {
			t.Errorf("%q: items %v skipped %v", id, run.Items, run.Skipped)
		}
		if len(q.quits) != 0 || len(r.h.stopCalls) != 0 {
			t.Errorf("%q: quits %v stops %v", id, q.quits, r.h.stopCalls)
		}
	}
}

func TestAnOpenCodeAgentStoppedByARestartIsBroughtBackInItsSessionWithItsModel(t *testing.T) {
	r := newFoldRig(t, true)
	ocChild(r)
	r.child.AgentModel = "opencode/big-pickle"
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
	if why != "" || it.Spec.Runtime != "opencode" || it.Spec.ID != ocSession || it.Spec.Dir != r.cwt || it.Spec.Model != "opencode/big-pickle" {
		t.Errorf("restore %q %+v", why, it.Spec)
	}
}

func TestAnOpenCodeRecordInASessionArborDidNotNameIsNeverBroughtBack(t *testing.T) {
	for _, id := range []string{"", "conv-a"} {
		for _, state := range []string{"paused", "stopped"} {
			_, h := newState(t, newFakeProvider("x"))
			st := h.self
			n := ownAgent(t, h, "keen", "keen", "/tmp/proj")
			n.AgentRuntime, n.ResumeID = "opencode", id
			n.Paused, n.StoppedByRestart = state == "paused", state == "stopped"
			h.cursor = n.ID
			if cmd := st.PauseOrResume(); cmd != nil || !strings.HasPrefix(h.notice, ocUnknown) || len(h.resumes) != 0 {
				t.Errorf("%q %s: w: cmd %v notice %q resumes %v", id, state, cmd != nil, h.notice, h.resumes)
			}
			if why := BringBackRefusal(n); !strings.HasPrefix(why, "keen: "+ocUnknown) {
				t.Errorf("%q %s: R: %q", id, state, why)
			}
			if _, why := st.restoreItemFor(n); !strings.Contains(why, ocUnknown) {
				t.Errorf("%q %s: restore %q", id, state, why)
			}
		}
	}
}

func TestARunningOpenCodeAgentInASessionArborDidNotNameIsNotPaused(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	n := ownAgent(t, h, "keen", "keen", "/tmp/proj")
	n.AgentRuntime, n.LiveKey = "opencode", "opencode:keen"
	h.sources = map[string]SideSource{"opencode:keen": {Folder: "/tmp/proj", ListedPane: "%1"}}
	h.cursor = n.ID
	drain(t, st, st.PauseOrResume())
	if st.StopPending() {
		drain(t, st, st.StopKey(keyOf("y")))
	}
	if !strings.Contains(h.notice, ocUnknown) || len(h.stopCalls) != 0 || n.Paused {
		t.Errorf("w: notice %q stops %v paused %v", h.notice, h.stopCalls, n.Paused)
	}
	n.ResumeID = ocSession
	if restartCandidate(n) != true {
		t.Error("a running OpenCode agent in its named session is not one a restart could stop")
	}
	n.ResumeID = "conv-a"
	if restartCandidate(n) {
		t.Error("an OpenCode agent in a session Arbor did not name is offered to R")
	}
}

func TestAnOpenCodeAgentArborDidNotStartIsNotPaused(t *testing.T) {
	_, h := newState(t, newFakeProvider("x"))
	st := h.self
	n := ownAgent(t, h, "keen", "keen", "/tmp/proj")
	n.AgentRuntime, n.ResumeID, n.Outside = "opencode", ocSession, true
	n.Process = tree.Process{ClaudePID: 100, ClaudeStart: "S1"}
	h.cursor = n.ID
	if cmd := st.PauseOrResume(); cmd != nil || !strings.Contains(h.notice, "Arbor didn't start this OpenCode agent") || len(h.stopCalls) != 0 {
		t.Errorf("cmd %v notice %q stops %v", cmd != nil, h.notice, h.stopCalls)
	}
}
