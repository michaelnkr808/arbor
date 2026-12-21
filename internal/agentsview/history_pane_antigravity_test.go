package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func TestAnAntigravityPaneGetsARecentLineWhenItEnds(t *testing.T) {
	s, _, alpha, _ := newState(t)
	born := time.Now().Add(-5 * time.Minute)
	runtime := programs.ByID(programs.IDAntigravity).Runtime
	basic := []CodexPane{{Name: "ag", Created: born, Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: runtime}}
	pollPanes(t, s, nil, nil, basic)
	pollPanes(t, s, nil, nil, basic)
	for range MissesToRemove + 2 {
		pollPanes(t, s, nil, nil, nil)
	}
	recs := historyByName(t, s)["ag"]
	if len(recs) != 1 {
		t.Fatalf("%d Recent lines, want 1: %+v", len(recs), recs)
	}
	if r := recs[0]; r.Runtime != runtime || r.HowItEnded != workspace.EndedVanished || r.Project != alpha.Name || !r.Started.Equal(born) {
		t.Errorf("line = %+v, want runtime %s, vanished, project %s, started at its tmux session's creation", r, runtime, alpha.Name)
	}
}
