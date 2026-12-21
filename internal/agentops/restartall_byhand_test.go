package agentops

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/ui"
)

func byHandRig(t *testing.T) *foldRig {
	t.Helper()
	r := newFoldRigMode(t, rigProjectParent)
	r.h.restartRows = []RestartRow{folderRestartRow(t, r), ownRestartRow(r), restartRow("hand", 555)}
	return r
}

func TestRestartAllNamesWhoItRestartsAndLeavesOutAHandStartedAgent(t *testing.T) {
	r := byHandRig(t)
	r.h.polled = true
	drain(t, r.st, r.st.BeginRestartAll())
	want := "Restart 2 idle agents? y/n (each keeps its conversation; 1 left out: started by hand, :restart NAME takes it; parent, own)"
	if r.h.notice != want {
		t.Fatalf("question:\n got %q\nwant %q", r.h.notice, want)
	}
	if view := r.st.AgentFoldView(); !strings.Contains(view, "Left out (started by hand; :restart NAME takes one): hand") {
		t.Errorf("pane lacks the left out line:\n%s", view)
	}
	r.press(t, "y")
	if len(r.h.outsideStops) != 0 {
		t.Errorf("the hand-started agent was stopped: %v", r.h.outsideStops)
	}
	if len(r.h.stopCalls) != 2 || len(r.h.resumes) != 2 {
		t.Errorf("stops %v resumes %v, want the two Arbor started", r.h.stopCalls, r.h.resumes)
	}
	if !strings.Contains(r.h.notice, "Restarted 2 agents") || !strings.Contains(r.h.notice, "1 left out: started by hand, :restart NAME takes it") {
		t.Errorf("result %q", r.h.notice)
	}
}

func TestRestartAllNamesTheAgentsOnAProjectHeadingToo(t *testing.T) {
	r := newFoldRigMode(t, rigProjectParent)
	hand := restartRow("hand", 555)
	hand.ProjectID = ""
	r.h.restartRows = []RestartRow{folderRestartRow(t, r), hand}
	r.h.polled = true
	drain(t, r.st, r.st.BeginRestartProject("", "Proj X"))
	want := "Restart 1 idle agent of Proj X? y/n (each keeps its conversation; 1 left out: started by hand, :restart NAME takes it; parent)"
	if r.h.notice != want {
		t.Fatalf("question:\n got %q\nwant %q", r.h.notice, want)
	}
}

func TestRestartAllWithOnlyHandStartedAgentsSaysWhy(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.restartRows = []RestartRow{restartRow("hand", 555), restartRow("hand2", 556)}
	r.h.polled = true
	if cmd := r.st.BeginRestartAll(); cmd != nil || r.st.AgentFoldOpen() {
		t.Fatal("a pane opened with nothing to restart")
	}
	if want := "No agent can be restarted right now (2 left out: started by hand, :restart NAME takes one)"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

func TestRestartByNameStillTakesAHandStartedAgent(t *testing.T) {
	r := byHandRig(t)
	r.h.polled = true
	drain(t, r.st, r.st.BeginRestartOne("claude:hand"))
	if !r.st.AgentFoldOpen() || !strings.HasPrefix(r.h.notice, "Restart 1 idle agent? y/n (each keeps its conversation; hand)") || strings.Contains(r.h.notice, "left out") {
		t.Fatalf("question %q", r.h.notice)
	}
	r.press(t, "y")
	if len(r.h.outsideStops) != 1 || r.h.outsideStops[0].PID != 555 || !reflect.DeepEqual(r.h.stopCalls, []string(nil)) {
		t.Errorf("stops %+v %v", r.h.outsideStops, r.h.stopCalls)
	}
	if len(r.h.keeps) != 1 {
		t.Errorf("resumes %+v", r.h.keeps)
	}
}

func TestRestartOnAHeadingWithOnlyHandStartedAgentsSaysWhy(t *testing.T) {
	r := newFoldRig(t, true)
	hand := restartRow("hand", 555)
	hand.ProjectID = ""
	r.h.restartRows = []RestartRow{hand}
	r.h.polled = true
	if cmd := r.st.BeginRestartProject("", "Proj X"); cmd != nil || r.st.AgentFoldOpen() {
		t.Fatal("a pane opened with nothing to restart")
	}
	if want := "No agent of Proj X can be restarted right now (1 left out: started by hand, :restart NAME takes it)"; r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

func TestRestartAllSaysSkippedAndLeftOutTogether(t *testing.T) {
	r := newFoldRig(t, true)
	busy := restartRow("busy", 556)
	busy.State = "working"
	r.h.restartRows = []RestartRow{busy, restartRow("hand", 555)}
	r.h.polled = true
	if cmd := r.st.BeginRestartAll(); cmd != nil || r.st.AgentFoldOpen() {
		t.Fatal("a pane opened with nothing to restart")
	}
	want := "No agent can be restarted right now (1 agent skipped, for example busy: working right now); 1 left out: started by hand, :restart NAME takes it"
	if r.h.notice != want {
		t.Errorf("notice %q, want %q", r.h.notice, want)
	}
}

func TestAQuestionAboutManyAgentsKeepsItsYNAndLeftOutNoteOnTwoRows(t *testing.T) {
	r := newFoldRig(t, true)
	run := &restartRun{ByHand: []string{"hand"}}
	for i := 0; i < 30; i++ {
		run.Items = append(run.Items, restartItem{Row: RestartRow{Name: fmt.Sprintf("agent-%02d", i)}})
	}
	r.st.fold = &agentFold{Phase: foldReady, Mode: modeRestartAll, Restart: run}
	q := r.st.restartHint()
	first, rest := ui.SplitPrompt(q, 80)
	t.Logf("first row: %q", first)
	t.Logf("second row: %q", rest)
	if !strings.Contains(first, "Restart 30 idle agents? y/n") {
		t.Errorf("the first row lacks the question and its y/n: %q", first)
	}
	if lines := ui.WrapText(ui.OneLine(q), 78); len(lines) != 2 {
		t.Errorf("the question takes %d rows at 80 columns, want 2: %q", len(lines), q)
	}
	if !strings.Contains(q, "1 left out: started by hand, :restart NAME takes it") || !strings.Contains(q, "agent-00, agent-01, agent-02 and 27 more") {
		t.Errorf("question %q", q)
	}
}
