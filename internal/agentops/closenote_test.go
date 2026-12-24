package agentops

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/michaelnkr808/arbor/internal/tree"
)

func TestTheNoteOfACloseStandsUntilItsNewStart(t *testing.T) {
	eachStop(t, func(t *testing.T, r *stopRig, _ func() tea.Cmd) {
		stopped := func() {
			token, err := r.st.noteStop(r.n, stopNote{For: stopToClose, Session: "keen"})
			if err != nil {
				t.Fatal(err)
			}
			r.st.book().stopping = map[string]bool{r.n.ID: true}
			r.st.handleStopOne(stopOneMsg{NodeID: r.n.ID, Name: "keen", Project: "p1", Noted: token, Note: stopNote{For: stopToClose, Session: "keen"}})
			r.n.Paused, r.n.StoppedByRestart = true, false
			_ = r.h.tree.SetClaudeState(r.n.ID, "paused", tree.StatusIdle)
		}
		stopped()
		delete(r.h.running, 100)
		r.h.entries = nil
		syncTimes(r.st, 3)
		if r.writers(t, 0, "") != 1 || !r.n.Paused {
			t.Fatalf("the note is gone before the new start; paused %v", r.n.Paused)
		}
		r.n.Paused = false
		syncTimes(r.st, 1)
		if left := r.writers(t, 0, ""); left != 0 {
			t.Fatalf("%d notes are left after the start", left)
		}
		r.h.running = map[int]string{100: "S1"}
		stopped()
		delete(r.h.running, 100)
		r.reopen(t)
		syncTimes(r.st, 3)
		if !r.n.StoppedByRestart || r.n.Paused || !strings.Contains(r.h.notice, "was stopped by :close, and Arbor was cut off before it started it again; R brings it back") {
			t.Errorf("stopped %v, paused %v, notice %q", r.n.StoppedByRestart, r.n.Paused, r.h.notice)
		}
	})
}
