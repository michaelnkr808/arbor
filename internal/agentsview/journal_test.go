package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/tracking"
)

// The start journal stands for one start only (agent-tracking.md, origin row
// 3): this window's start record of tmux session par (pane %3, the process
// it started) names that very process. A hand copy of the agent's
// conversation in another pane of the same session (later rounds) is
// not it, also though it is in the session the record is kept under: it
// gets no start record, and is drawn as an agent Arbor did not start.
func TestAHandCopyInTheAgentsSessionHasNoStartRecord(t *testing.T) {
	r := newPollRig(t)
	r.add(t, pollAgent{id: "term-a", sid: "conv", session: "par", pane: "%3", pid: 300, cwd: r.web.Path})
	r.add(t, pollAgent{id: "term-hand", sid: "conv-hand", session: "par", pane: "%9", pid: 500, cwd: r.web.Path})
	r.s.agents.Started["par"] = StartedAgent{At: time.Now(), ProjectID: r.web.ID, Pane: "%3", PID: 300, Start: r.procs.starts[300], Skip: true}
	r.poll(t)
	if w := r.s.whoIs(sessionOf(t, r.s, "term-a")); w.journal != "par" || w.origin != tracking.ByJournal {
		t.Errorf("the agent Arbor started: %+v", w)
	}
	if w := r.s.whoIs(sessionOf(t, r.s, "term-hand")); w.journal != "" || w.startedByArbor() {
		t.Errorf("the hand copy: %+v", w)
	}
	for _, e := range r.s.TreeEntriesByProject()[r.web.ID] {
		switch e.ID {
		case "term-a":
			if !e.StartedHere || e.StartedPane != "%3" || !e.StartedSkip {
				t.Errorf("the agent's entry: %+v", e)
			}
		case "term-hand":
			if e.StartedHere || e.StartedSkip {
				t.Errorf("the hand copy's entry carries the start record: %+v", e)
			}
		}
	}
}
