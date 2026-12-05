package agentops

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/tracking"
)

// Right after the y of a pause the pane only works: it is still drawn, but it
// no longer takes the keys, so a ":" typed at once opens the command line
// (before, the pane took it and the Enter that followed landed on the list).
func TestAWorkingPaneLeavesTheKeysToTheList(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	if !r.st.ConfirmOpen() {
		t.Fatal("the pause question does not take its y/n")
	}
	cmd := r.st.ConfirmKey(keyOf("y"))
	if cmd == nil || !r.st.AgentFoldOpen() {
		t.Fatalf("y started nothing: %q", r.h.notice)
	}
	if r.st.ConfirmOpen() {
		t.Error("the working pane still takes the keys")
	}
	drain(t, r.st, cmd)
	if r.st.AgentFoldOpen() {
		t.Error("the pane stayed after the pause's answer")
	}
}

// Node ids repeat across projects: an answer about node X of another project
// is never taken by the pane about node X of this one, neither while the
// engine works on that other project (foldOf) nor while it works on this one
// (Update's guard).
func TestAnAnswerOfAnotherProjectNeverTakesThisProjectsPane(t *testing.T) {
	r := newFoldRig(t, true)
	r.pause(t)
	r.press(t, "y") // paused: the pane is closed again
	r.h.cursor = r.child.ID
	if cmd := r.st.PauseOrResume(); cmd == nil || !r.st.AgentFoldOpen() { // w again: the resume runs, its answer not back yet
		t.Fatalf("no resume pane: %q", r.h.notice)
	}
	answer := resumeDoneMsg{NodeID: r.child.ID, Project: "p2", Pane: tracking.Pane{Session: "elsewhere", ID: "%99", First: tracking.Proc{PID: 99}}}
	if _, handled := updateIn(r.st, answer); !handled { // the engine pointed at p2, as the shell does
		t.Fatal("the answer was not handled")
	}
	if !r.st.AgentFoldOpen() || r.h.tree.Get(r.child.ID).Process.TmuxPane == "%99" {
		t.Error("p1's pane took an answer of p2 while the engine worked on p2")
	}
	if _, handled := r.st.Update(answer); !handled { // the engine still on p1
		t.Fatal("the answer was not handled")
	}
	if !r.st.AgentFoldOpen() || r.h.tree.Get(r.child.ID).Process.TmuxPane == "%99" {
		t.Error("p1's pane took an answer of p2 while the engine worked on p1")
	}
}

// The open question or pane says which project it is about, from the key
// that opened it to its answer, so the shell answers it there and keeps that
// project's records meanwhile; :restart's pane spans projects and holds each
// project it still has an agent of.
func TestFlowProjectLastsUntilTheAnswer(t *testing.T) {
	r := newFoldRig(t, true)
	if p := r.st.FlowProject(); p != "" || r.st.Holds("p1") {
		t.Fatalf("nothing is open, but FlowProject = %q", p)
	}
	r.pause(t)
	if p := r.st.FlowProject(); p != "p1" || !r.st.Holds("p1") || r.st.Holds("p2") {
		t.Fatalf("with the pause question open FlowProject = %q", p)
	}
	r.press(t, "y")
	if p := r.st.FlowProject(); p != "" {
		t.Errorf("after the pause's answer FlowProject = %q", p)
	}

	r.h.restartRows = []RestartRow{inProject(restartRow("alpha", 101), "pa")}
	r.beginRestart(t)
	if p := r.st.FlowProject(); p != "" || !r.st.Holds("pa") || r.st.Holds("pb") {
		t.Errorf(":restart's pane: FlowProject %q, holds pa %v", p, r.st.Holds("pa"))
	}
}
