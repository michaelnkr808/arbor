package agentsview

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/claudecode"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/crew"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func agentRowNames(s *State, projectID string) []string {
	var out []string
	for _, r := range s.AgentRows() {
		if r.ProjectID == projectID && !r.Head && !r.Header && !r.Worker && !r.WorkersGroup && !r.FinishedGroup && r.Key != "" {
			out = append(out, r.Name)
		}
	}
	return out
}

func TestRowsKeepTheirPlaceWhateverTheAgentsDo(t *testing.T) {
	s, h, alpha, _ := newState(t)
	add := func(title string) *tree.Node {
		n, err := h.tree.AddAgentNode(tree.RootID, title, tree.NodeAgent, "")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	add("zed").ClaudeID = "zed"
	add("mid").Paused = true
	add("amy").ClaudeID = "amy"
	place(s, map[string]workspace.Project{"zed": alpha, "amy": alpha},
		session("zed", claudecode.StateIdle), session("amy", claudecode.StateWorking))
	want := []string{"zed", "mid", "amy"}
	if got := agentRowNames(s, alpha.ID); !slices.Equal(got, want) {
		t.Errorf("amy working, mid paused: %q, want %q", got, want)
	}
	s.agents.Sessions[0].State, s.agents.Sessions[1].State = claudecode.StateNeedsYou, claudecode.StateIdle
	if got := agentRowNames(s, alpha.ID); !slices.Equal(got, want) {
		t.Errorf("zed asks, amy idle: %q, want %q", got, want)
	}
}

func TestACrewLeadKeepsItsPlaceThroughWorkersAndAPause(t *testing.T) {
	s, h, alpha, _ := newState(t)
	first, err := h.tree.AddAgentNode(tree.RootID, "first", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	first.ClaudeID = "first"
	boss, err := h.tree.AddAgentNode(tree.RootID, "boss", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	boss.ClaudeID = "boss"
	place(s, map[string]workspace.Project{"first": alpha, "boss": alpha},
		session("first", claudecode.StateIdle), session("boss", claudecode.StateIdle))
	want := []string{"first", "boss"}
	check := func(when string) {
		t.Helper()
		if got := agentRowNames(s, alpha.ID); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	check("no workers")
	s.agents.Crews = map[string]crew.Lead{"boss": {Workers: []crew.Worker{worker("w1", "a job", false, crew.Report{})}}}
	check("boss got its first worker")
	s.agents.Crews = map[string]crew.Lead{"boss": {Err: errors.New("unreadable")}}
	check("the workers read failed")
	s.agents.Crews = map[string]crew.Lead{"boss": {Workers: []crew.Worker{worker("w1", "a job", false, crew.Report{})}}}
	boss.Paused = true
	place(s, map[string]workspace.Project{"first": alpha}, session("first", claudecode.StateIdle))
	check("boss paused")
	boss.Paused = false
	place(s, map[string]workspace.Project{"first": alpha, "boss": alpha},
		session("first", claudecode.StateIdle), session("boss", claudecode.StateWorking))
	check("boss back")
}

func TestRecentListsOnlyAgentsThatEndedEachOnceInPlainWords(t *testing.T) {
	s, h, alpha, _ := newState(t)
	napper, err := h.tree.AddAgentNode(tree.RootID, "napper", tree.NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	napper.Paused, napper.Process.TmuxSession, napper.ResumeID = true, "napper", "conv-napper"
	busy := session("busy", claudecode.StateIdle)
	busy.SessionID = "conv-busy"
	place(s, map[string]workspace.Project{"busy": alpha}, busy)
	now := s.HistoryNow()
	s.history.Day = now.Format(workspace.DayLayout)
	s.history.Today = []workspace.HistoryRecord{
		{Name: "gone", Conversation: "conv-gone", ProjectID: alpha.ID, Project: "alpha", Ended: now, HowItEnded: workspace.EndedVanished},
		{Name: "napper", Conversation: "conv-napper", ProjectID: alpha.ID, Project: "alpha", Ended: now.Add(-time.Minute), HowItEnded: workspace.EndedVanished},
		{Name: "busy", Conversation: "conv-busy", ProjectID: alpha.ID, Project: "alpha", Ended: now.Add(-2 * time.Minute), HowItEnded: workspace.EndedFinished},
		{Name: "gone", Conversation: "conv-gone", ProjectID: alpha.ID, Project: "alpha", Ended: now.Add(-3 * time.Minute), HowItEnded: workspace.EndedVanished},
		{Name: "busy", Tmux: "busy", ProjectID: alpha.ID, Project: "alpha", Runtime: "codex", Ended: now.Add(-4 * time.Minute), HowItEnded: workspace.EndedVanished},
	}
	s.history.Open = true
	var names []string
	for _, r := range s.AgentRows() {
		if r.ProjectID == RecentKey && !r.Head {
			names = append(names, r.Name)
		}
	}
	if !slices.Equal(names, []string{"gone", "busy"}) {
		t.Fatalf("Recent lists %q, want gone once and the other busy that only shares a name", names)
	}
	s.PointAgentsAt(RecordKeys(s.history.Today)[0])
	if pane := s.Detail(80, 14); strings.Contains(pane, "vanished") || !strings.Contains(pane, "its program closed") {
		t.Errorf("the record says:\n%s", pane)
	}
}

func TestAPausedAgentIsNotWrittenAsAnEnd(t *testing.T) {
	s, h, n := vanishedRig(t)
	n.Paused = true
	believeEnds(s)
	if len(s.history.Pending) != 0 || len(s.history.Ends) != 0 {
		t.Fatalf("a pause was written as an end: %d record(s), %d pending", len(s.history.Pending), len(s.history.Ends))
	}
	if s.history.Recorded["worker"] {
		t.Fatal("the pause marked the life as recorded, so its real end would be skipped")
	}
	n.Paused = false
	s.HistoryListener([]common.AgentEvent{{Kind: common.EventEnded, Name: "worker", Tmux: "worker"}})
	delete(h.nodes, "s1")
	believeEnds(s)
	if len(s.history.Pending) != 1 {
		t.Errorf("its real end got %d record(s), want 1", len(s.history.Pending))
	}
	if got := HowItEndedWords(workspace.EndedVanished); got != "its program closed" {
		t.Errorf("an old file's vanished end reads %q", got)
	}
}
