package agentsview

import (
	"strings"
	"testing"
	"time"
)

// d and :restart on a "starting" row say why they did nothing: in a moment
// while the start is young, and once it has taken longer than a start takes
// (it may wait on a prompt), that it has not finished starting and Enter
// opens it.
func TestKeysOnAStartingRowSayWhatIsTrue(t *testing.T) {
	s, h, _, _ := newState(t)
	pid := s.host.Project().ID
	s.agents.Started = map[string]StartedAgent{
		"young": {At: time.Now(), ProjectID: pid},
		"stuck": {At: time.Now().Add(-time.Hour), ProjectID: pid},
	}
	states := map[string]string{}
	for _, r := range s.RestartRows() {
		states[r.Key] = r.State
	}
	if states["tmux:young"] != StartingState || states["tmux:stuck"] != StartLateState {
		t.Errorf("restart rows' states: %v", states)
	}
	s.PointAgentsAt("tmux:young")
	if aim, _ := s.DeleteTarget(); aim != DeleteNothing || !strings.Contains(h.notice, "young is still starting, so d did nothing; try again in a moment") {
		t.Errorf("d on a young starting row: %v %q", aim, h.notice)
	}
	s.PointAgentsAt("tmux:stuck")
	row, ok := s.CursorRow()
	if !ok || !row.StartLate {
		t.Fatalf("cursor on %q (%v), late %v", row.Key, ok, row.StartLate)
	}
	if why := s.StartingWhy(row, "r"); !strings.Contains(why, "stuck has not finished starting, so r did nothing; Enter opens it to see why") {
		t.Errorf("r on a late starting row: %q", why)
	}
}
