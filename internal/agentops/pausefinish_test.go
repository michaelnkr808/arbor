package agentops

import (
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// Arbor can end at any point between a pause's y and its answer coming
// back (q, :quit, Ctrl+C, a signal): FinishPause, run on the way out, makes
// every one of those points end as a paused record that w resumes, never a
// stopped agent with no record (a single w and a project's pause alike).
func TestAPauseCutShortByAQuitStillEndsPaused(t *testing.T) {
	points := map[string]func(t *testing.T, cmd tea.Cmd){
		// y pressed; Bubbletea never ran the command.
		"before the stop": func(t *testing.T, cmd tea.Cmd) {},
		// The command runs while Arbor goes: FinishPause waits for it.
		"during the stop": func(t *testing.T, cmd tea.Cmd) {
			var wg sync.WaitGroup
			wg.Add(1)
			go func() { defer wg.Done(); cmd() }()
			t.Cleanup(wg.Wait)
		},
		// The stop is done; its answer never reached Update.
		"after the stop, before the record": func(t *testing.T, cmd tea.Cmd) { cmd() },
	}
	for name, cut := range points {
		t.Run(name, func(t *testing.T) {
			r := newFoldRig(t, true)
			r.pause(t)
			cmd := r.st.ConfirmKey(keyOf("y"))
			if cmd == nil || r.st.fold == nil || r.st.fold.Phase != foldWorking {
				t.Fatalf("y started nothing: %q", r.h.notice)
			}
			resume := r.st.fold.Plan.ResumeID
			cut(t, cmd)
			if !r.st.FinishPause() {
				t.Fatal("FinishPause found no pause under way")
			}
			n := r.h.tree.Get(r.child.ID)
			if !n.Paused || n.ResumeID != resume || resume == "" {
				t.Errorf("not a paused record: paused %v resume %q (want %q); notice %q", n.Paused, n.ResumeID, resume, r.h.notice)
			}
			if len(r.h.stopCalls) != 1 {
				t.Errorf("stopped %d times", len(r.h.stopCalls))
			}
			if r.st.AgentFoldOpen() || r.st.FinishPause() {
				t.Error("the pause is still under way")
			}
			// The answer arriving late changes nothing.
			r.st.handlePauseDone(pauseDoneMsg{NodeID: r.child.ID, Stop: "was stopped"})
			if !r.h.tree.Get(r.child.ID).Paused {
				t.Error("a late answer undid the pause")
			}
		})
	}
}

// PauseRunning (w on a project's heading) only ever pauses: an agent that
// another window paused a moment ago is refused, never resumed.
func TestPauseRunningNeverResumes(t *testing.T) {
	r := newFoldRig(t, true)
	r.h.cursor = r.child.ID
	r.h.tree.Get(r.child.ID).Paused = true
	cmd, started := r.st.PauseRunning()
	if started || cmd != nil || r.st.AgentFoldOpen() || len(r.h.resumes) != 0 || !strings.Contains(r.h.notice, "paused already") {
		t.Errorf("started %v, resumes %v, notice %q", started, r.h.resumes, r.h.notice)
	}
	r.h.tree.Get(r.child.ID).Paused = false
	cmd, started = r.st.PauseRunning()
	if !started || cmd == nil {
		t.Fatalf("a running agent was not paused: %q", r.h.notice)
	}
	drain(t, r.st, cmd)
	if !r.h.tree.Get(r.child.ID).Paused {
		t.Errorf("not paused: %q", r.h.notice)
	}
}
