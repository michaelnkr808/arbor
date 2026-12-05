package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The listing of a process Arbor stopped on purpose (w, p) is drawn as the
// agent's paused row (tracking Index.Stopped, rule row 2) only while it is
// provably that process: its pid with the start the record holds, or its pid
// with no process left (the list lags a stop by one poll). A live process on
// that pid that started at another time, or one ps can't tell, is always
// drawn: after a tmux server restart pids and pane ids are reused, and a
// claude in a reused %3 must never hide behind an old record (found in review). An agent a tmux restart stopped (no stop of Arbor's noted) hides
// only the ended listing of its own process in its own pane.
func TestTheListingOfAStoppedProcessIsHiddenOnlyWhileItIsThatProcess(t *testing.T) {
	s, h, alpha, _ := newState(t)
	h.tree = tree.NewManager("Root")
	n, err := h.tree.AddAgentNode(tree.RootID, "keen", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID = "old"
	tracking.WriteProcess(n, tracking.Written{Pane: tracking.Pane{Server: "srv1", Session: "keen", ID: "%3", First: tracking.Proc{PID: 300, Start: "S300"}}, At: time.Now()})
	n.Paused = true
	tracking.Stopped(n) // what w and p note when they stop it
	live := claudecode.Session{ID: "term-new", SessionID: "x", Cwd: alpha.Path, Kind: claudecode.KindInteractive, PID: 300, State: claudecode.StateIdle}
	place(s, nil, live)
	s.agents.Groups = groupSessions(s.host.Workspace(), []claudecode.Session{live})
	s.agents.TmuxNames = map[string]string{"term-new": "keen"}
	s.agents.TmuxPanes = map[string]string{"term-new": "%3"}
	s.agents.PanePIDs = map[string]int{"term-new": 300}
	r := &s.agents.restore
	r.server, r.serverOK = "srv1", true

	listed := func() bool {
		for _, row := range s.AgentRows() {
			if row.Session != nil && row.Session.ID == "term-new" {
				return true
			}
		}
		return false
	}
	r.starts = map[string]string{"term-new": "S300"}
	if listed() {
		t.Error("the very process the pause stopped is still drawn beside its paused row")
	}
	r.starts, r.pidStarts, r.asked = nil, map[int]string{}, map[int]bool{300: true}
	if listed() {
		t.Error("the ended listing of the stopped process is still drawn beside its row")
	}
	r.starts = map[string]string{"term-new": "S999"}
	if !listed() {
		t.Error("a live claude on the reused pid (another start) is hidden")
	}
	r.starts, r.asked = nil, nil
	if !listed() {
		t.Error("a listing ps can't tell about is hidden")
	}
	tracking.ForgetReplaced(n)
	n.Paused, n.StoppedByRestart = false, true
	r.starts, r.pidStarts, r.asked = map[string]string{"term-new": "S999"}, map[int]string{300: "S999"}, map[int]bool{300: true}
	if !listed() {
		t.Error("stopped by a tmux restart: a live claude on its reused pid and pane is hidden")
	}
	r.starts, r.pidStarts = nil, map[int]string{}
	if listed() {
		t.Error("stopped by a tmux restart: the ended listing of its own process is still drawn beside its row")
	}
}
