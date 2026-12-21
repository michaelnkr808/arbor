package app

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/tracking"
	"github.com/michaelnkr808/arbor/internal/tree"
)

// The lookups of a listed agent's record ask the one rule (internal/tracking): the record of the
// process Arbor started, wherever it is seen, and never another process's.
func TestTheTrackingSwitchFindsRecordsByTheirProcess(t *testing.T) {
	type listing struct {
		name                 string
		pid                  int
		start, session, pane string
		want                 bool // the record's own process
	}
	for _, l := range []listing{
		{"the agent in its own session", 300, "S300", "fa", "%3", true},
		{"the agent shown beside Arbor (listed under Arbor's session)", 300, "S300", "main", "%3", true},
		{"the agent's session renamed", 300, "S300", "fa-renamed", "%3", true},
		{"a hand copy in a tmux session of its own", 500, "S500", "plain", "%20", false},
		{"a hand copy in another pane of the agent's session", 501, "S501", "fa", "%9", false},
		{"its pid reused by another process", 300, "S999", "other", "%30", false},
		// The old lookup takes this one for the agent (same pid, same pane):
		// the rule does not, as its start time differs.
		{"its pid reused in its own pane", 300, "S999", "fa", "%3", false},
	} {
		for _, paused := range []bool{false, true} {
			s := newFoldScene(t, false, false, true)
			rec, err := s.m.tree.AddAgentNode(tree.RootID, "fa", tree.NodeAgent, "")
			if err != nil {
				t.Fatal(err)
			}
			rec.ClaudeID, rec.AgentRuntime, rec.Kept, rec.ResumeID = "term-conv", tree.RuntimeClaude, true, "conv"
			tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv1", Session: "fa", ID: "%3", First: tracking.Proc{PID: 300, Start: "S300"}}, At: time.Now()})
			rec.Paused = paused
			in := s.m.agents.Inner()
			id := "term-conv"
			in.Sessions = append(in.Sessions, claudecode.Session{ID: id, SessionID: "conv", PID: l.pid, State: claudecode.StateIdle})
			in.TmuxNames = map[string]string{id: l.session}
			in.TmuxPanes = map[string]string{id: l.pane}
			in.PanePIDs = map[string]int{id: l.pid}
			s.m.agents.SetPollFacts(map[string]string{id: l.start}, "srv1")
			s.m.trackStale() // as the poll that read these would

			got := s.m.claudeNodeIn(s.m.project.ID, id)
			wantRec := l.want && !paused // a paused record stands for no process
			switch {
			case wantRec && (got == nil || got.ID != rec.ID):
				t.Errorf("%s, paused %v: the record is not found: %v", l.name, paused, got)
			case !wantRec && got != nil:
				t.Errorf("%s, paused %v: found %s, want none", l.name, paused, got.ID)
			}
			if node := s.m.oneNodeFor("claude:" + id); !wantRec && node == rec.ID {
				t.Errorf("%s, paused %v: the row's keys go to the agent's record", l.name, paused)
			}
			if n := s.m.tv.ClaudeNodeFor(id); wantRec != (n != nil && n.ID == rec.ID) {
				t.Errorf("%s, paused %v: the Tree's lookup gives %v", l.name, paused, n)
			}
		}
	}
}

// The Index is built again when anything the rule reads changes: here only
// the tmux server, which ends a legacy record's binding.
func TestTheTrackingIndexFollowsATmuxServerChange(t *testing.T) {
	s := newFoldScene(t, false, false, true)
	rec, err := s.m.tree.AddAgentNode(tree.RootID, "fa", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	// A record of an earlier build: its pid, pane and session, no start.
	rec.ClaudeID, rec.AgentRuntime, rec.Kept, rec.ResumeID = "term-conv", tree.RuntimeClaude, true, "conv"
	rec.Process.TmuxSession, rec.Process.TmuxPane, rec.Process.TmuxPID = "fa", "%3", 300
	in := s.m.agents.Inner()
	in.Sessions = append(in.Sessions, claudecode.Session{ID: "term-conv", SessionID: "conv", PID: 300, State: claudecode.StateIdle})
	in.TmuxNames = map[string]string{"term-conv": "fa"}
	in.TmuxPanes = map[string]string{"term-conv": "%3"}
	s.m.agents.SetPollFacts(map[string]string{"term-conv": "S300"}, "srv1")
	s.m.track = trackState{} // this run's first poll saw srv1 (the scene's own polls saw the fake tmux)
	s.m.trackBaseline()
	if got := s.m.claudeNodeIn(s.m.project.ID, "term-conv"); got == nil || got.ID != rec.ID {
		t.Fatalf("the legacy record is not found: %v", got)
	}
	s.m.agents.SetPollFacts(map[string]string{"term-conv": "S300"}, "srv2") // the tmux server was replaced
	s.m.trackStale()                                                        // as that poll does
	if got := s.m.claudeNodeIn(s.m.project.ID, "term-conv"); got != nil {
		t.Errorf("a legacy record stayed bound across a tmux server change: %v", got.ID)
	}
}

// A poll writes what the rule learned : a record of an
// earlier build bound by its pid, pane and conversation (row 6a) takes the
// listed process's pid and start, so from then on that process binds it
// wherever it goes; and the process a start replaced is forgotten once no
// listing shows it.
func TestAPollWritesWhatTheRuleLearned(t *testing.T) {
	r := newCloseEnv(t)
	m := r.m
	n := m.tree.Get(r.nodes["solo"])
	if n.Process.AgentPID <= 1 || n.Process.AgentPID != n.Process.TmuxPID || n.Process.AgentStart != listedStart {
		t.Fatalf("the legacy record did not learn its process: agent %d %q (pid %d)", n.Process.AgentPID, n.Process.AgentStart, n.Process.TmuxPID)
	}
	n.Process.ReplacedPID, n.Process.ReplacedStart = n.Process.TmuxPID, listedStart // still listed: kept
	r.list(nil)
	r.poll(t)
	if n.Process.ReplacedPID == 0 {
		t.Error("a replaced process still listed was forgotten")
	}
	r.list(map[string]string{"solo": "gone"})
	r.poll(t)
	if n.Process.ReplacedPID != 0 || n.Process.ReplacedStart != "" {
		t.Errorf("a replaced process no poll lists is still noted: %d %q", n.Process.ReplacedPID, n.Process.ReplacedStart)
	}
}

// The app's index builder (trackFacts) leaves a record of a program Arbor
// does not know out, even one holding the very process a Claude listing
// shows: the listing gets no record. The same record with Claude's word
// binds it, so the rig reaches the binding.
func TestTheAppsIndexLeavesAnUnknownRecordOut(t *testing.T) {
	for _, word := range []string{"zzz", "opencode", "", tree.RuntimeClaude} {
		s := newFoldScene(t, false, false, true)
		rec, err := s.m.tree.AddAgentNode(tree.RootID, "fa", tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		rec.ClaudeID, rec.AgentRuntime, rec.Kept, rec.ResumeID = "term-conv", word, true, "conv"
		tracking.WriteProcess(rec, tracking.Written{Pane: tracking.Pane{Server: "srv1", Session: "fa", ID: "%3", First: tracking.Proc{PID: 300, Start: "S300"}}, At: time.Now()})
		in := s.m.agents.Inner()
		id := "term-conv"
		in.Sessions = append(in.Sessions, claudecode.Session{ID: id, SessionID: "conv", PID: 300, State: claudecode.StateIdle})
		in.TmuxNames = map[string]string{id: "fa"}
		in.TmuxPanes = map[string]string{id: "%3"}
		in.PanePIDs = map[string]int{id: 300}
		s.m.agents.SetPollFacts(map[string]string{id: "S300"}, "srv1")
		s.m.trackStale()

		_, node, ok := s.m.trackIndex().Record(tracking.Local, id)
		claude := word == "" || word == tree.RuntimeClaude
		if bound := ok && node == rec.ID; bound != claude {
			t.Errorf("word %q: the index binds the listing to the record: %v", word, bound)
		}
	}
}
