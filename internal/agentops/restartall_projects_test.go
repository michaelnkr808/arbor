package agentops

import (
	"reflect"
	"strings"
	"testing"
)

func inProject(r RestartRow, id string) RestartRow {
	r.ProjectID = id
	return r
}

// One :restart lists the agents of two other projects, plans each in its own
// project and restarts each in its own project, one at a time, and no project
// is opened: the engine works on the open project again at the end.
func TestRestartCoversEveryProjectWithoutOpeningAny(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{
		inProject(restartRow("alpha", 101), "pa"),
		inProject(restartRow("beta", 102), "pb"),
		inProject(restartRow("gamma", 103), "pa"),
	}
	r.beginRestart(t)
	view := r.st.AgentFoldView()
	for _, want := range []string{"Restart 3 idle agents?", "alpha", "beta", "gamma"} {
		if !strings.Contains(view, want) {
			t.Errorf("pane lacks %q:\n%s", want, view)
		}
	}
	if want := []string{"p1", "pa", "pb"}; !reflect.DeepEqual(r.h.inProjects, want) {
		t.Errorf("planned in %v, want %v", r.h.inProjects, want)
	}
	if r.h.bound != "" {
		t.Errorf("the engine still works on %q after the plan", r.h.bound)
	}
	r.h.rowsAsked = nil
	r.press(t, "y")
	// Each agent is checked again (RestartRows) in its own project, right
	// before it is restarted.
	if want := []string{"pa", "pa", "pb"}; !reflect.DeepEqual(r.h.rowsAsked, want) {
		t.Errorf("the run worked in %v, want %v", r.h.rowsAsked, want)
	}
	if r.h.bound != "" || r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Restarted 3 agents") {
		t.Errorf("bound %q, pane %v, notice %q", r.h.bound, r.st.AgentFoldOpen(), r.h.notice)
	}
	if len(r.h.outsideStops) != 3 {
		t.Errorf("stops = %v", r.h.outsideStops)
	}
}

// :restart on a project's heading plans and restarts that project's agents
// only; the other project's agent is neither in the plan nor in the pane.
func TestRestartOnAHeadingCoversOnlyThatProject(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{
		inProject(restartRow("alpha", 101), "pa"),
		inProject(restartRow("beta", 102), "pb"),
		inProject(restartRow("gamma", 103), "pa"),
	}
	r.h.polled = true
	drain(t, r.st, r.st.beginRestartProject("pa", "Proj A", false))
	if !r.st.AgentFoldOpen() {
		t.Fatalf("no pane; notice %q", r.h.notice)
	}
	view := r.st.AgentFoldView()
	for _, want := range []string{"Restart 2 idle agents of Proj A?", "alpha", "gamma"} {
		if !strings.Contains(view, want) {
			t.Errorf("pane lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "beta") || !strings.Contains(r.h.notice, "of Proj A? y/n") {
		t.Errorf("another project's agent is in the pane, or the question lacks the project: %q\n%s", r.h.notice, view)
	}
	for _, p := range r.h.inProjects {
		if p == "pb" {
			t.Errorf("planned in pb too: %v", r.h.inProjects)
		}
	}
	r.press(t, "y")
	if len(r.h.outsideStops) != 2 || !strings.Contains(r.h.notice, "Restarted 2 agents") {
		t.Errorf("stops %v notice %q", r.h.outsideStops, r.h.notice)
	}
}

// A heading whose project has nothing to restart says so, and opens no pane.
func TestRestartOnAHeadingWithNothingToRestart(t *testing.T) {
	r := newFoldRig(t, true)
	busy := inProject(restartRow("busy", 101), "pa")
	busy.State = "working"
	r.h.restartRows = []RestartRow{busy, inProject(restartRow("beta", 102), "pb")}
	r.h.polled = true
	drain(t, r.st, r.st.BeginRestartProject("pa", "Proj A"))
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "No agent of Proj A can be restarted") || !strings.Contains(r.h.notice, "busy: working right now") {
		t.Errorf("pane %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
	drain(t, r.st, r.st.BeginRestartProject("pc", "Proj C"))
	if r.st.AgentFoldOpen() || !strings.Contains(r.h.notice, "Proj C has no running agent") {
		t.Errorf("empty project: pane %v notice %q", r.st.AgentFoldOpen(), r.h.notice)
	}
}

// A project that can't be planned in (its lock can't be had) is said plainly
// and the others still go.
func TestRestartSaysPlainlyWhenAProjectCannotBePlanned(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{inProject(restartRow("alpha", 101), "pa"), inProject(restartRow("beta", 102), "pb")}
	r.h.inErr = map[string]string{"pa": "Proj A is open in another Arbor window right now"}
	r.beginRestart(t)
	run := r.st.fold.Restart
	if len(run.Items) != 1 || run.Items[0].Row.Name != "beta" {
		t.Fatalf("items = %+v", run.Items)
	}
	if len(run.Skipped) != 1 || !strings.Contains(run.Skipped[0].Why, "open in another Arbor window") {
		t.Errorf("skipped = %+v", run.Skipped)
	}
	r.press(t, "y")
	if r.h.bound != "" || !strings.Contains(r.h.notice, "Restarted 1 agent") {
		t.Errorf("bound %q notice %q", r.h.bound, r.h.notice)
	}
}

// An answer of the run that belongs to another project than the one the
// engine works on is never recorded there (node ids repeat across projects).
func TestRestartStepOfAnotherProjectIsNotRecordedHere(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{inProject(restartRow("alpha", 101), "pa")}
	r.beginRestart(t)
	r.st.fold.Phase = foldWorking
	if cmd, handled := r.st.Update(restartStepMsg{Index: 0, Project: "pa"}); !handled || cmd != nil {
		t.Fatalf("handled %v cmd %v", handled, cmd != nil)
	}
	if run := r.st.fold.Restart; run.Next != 0 || len(run.Done)+len(run.Failed) != 0 {
		t.Errorf("the answer for pa was taken in p1: %+v", run)
	}
}
