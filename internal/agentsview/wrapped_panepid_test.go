package agentsview

import "testing"

func TestAWrappedClaudeArborStartedCarriesItsPanesFirstProcess(t *testing.T) {
	r := newPollRig(t)
	r.add(t, wrappedClaude(r, "term-c", "conv-c", 4501))
	journalStarted(t, r, 4501)
	r.poll(t)
	if e := entryOf(t, r, "term-c"); !e.StartedHere || e.Outside || e.PanePID != wrapperPID || e.PaneStart != wrapperStart {
		t.Errorf("a claude proved by the journal: started here %v, outside %v, pane process %d %q, want the wrapper %d", e.StartedHere, e.Outside, e.PanePID, e.PaneStart, wrapperPID)
	}
}

func TestAWrappedClaudeProvedByItsMarksCarriesItsPanesFirstProcess(t *testing.T) {
	r := newPollRig(t)
	readsShells(r)
	r.specialist(t, func(a *pollAgent) { a.wrappers = []int{wrapperPID} })
	r.poll(t)
	r.h.project = r.api
	if e := entryOf(t, r, "term-r"); !e.StartedHere || e.Outside || e.PanePID != wrapperPID || e.PaneStart != wrapperStart {
		t.Errorf("a claude proved by its marks: started here %v, outside %v, pane process %d %q, want the wrapper %d", e.StartedHere, e.Outside, e.PanePID, e.PaneStart, wrapperPID)
	}
}
