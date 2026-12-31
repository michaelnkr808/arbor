package app

import (
	"strings"
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/tree"
	"github.com/michaelnkr808/arbor/internal/workspace"
)

func searchEndedLine(t *testing.T, m *Model, rec workspace.HistoryRecord) {
	t.Helper()
	if err := m.ws.AppendHistory(rec); err != nil {
		t.Fatal(err)
	}
	m.agents.HandleHistoryDone(agentsview.HistoryDoneMsg{Rec: rec})
}

func enterOnEndedNeedy(t *testing.T, m *Model) {
	t.Helper()
	openSearch(t, m)
	typeWords(m, "lantern")
	settleSearch(t, m, pressCmd(m, "enter"))
	a := m.search.agents[searchConvNeedy]
	a.liveKey, a.nodeID = "claude:gone00000", "no-such-record"
	m.search.agents[searchConvNeedy] = a
	for i, h := range m.search.hits {
		if h.ConversationID == searchConvNeedy {
			m.search.sel = searchHitKey(m.search.hits[i])
		}
	}
	press(m, "enter")
}

func searchEarlierConv(t *testing.T, s *searchScene, name, conv string) {
	t.Helper()
	for _, st := range s.m.usableStores() {
		for _, n := range st.tree.State().Nodes {
			if n.Type == tree.NodeAgent && n.Title == name {
				n.PrevResumeIDs = append(n.PrevResumeIDs, conv)
				return
			}
		}
	}
	t.Fatalf("no record of %s", name)
}

func TestSearchEnterOnAnEndedAgentGoesToTheRecentLineOfItsConversation(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	now := time.Now()
	ours := workspace.HistoryRecord{Name: "needy", Conversation: searchConvNeedy, ProjectID: s.a.ID, Project: s.a.Name, Ended: now.Add(-time.Nanosecond), HowItEnded: workspace.EndedFinished}
	reused := workspace.HistoryRecord{Name: "needy", Conversation: "another-conversation", ProjectID: s.a.ID, Project: s.a.Name, Ended: now, HowItEnded: workspace.EndedVanished}
	searchEndedLine(t, m, ours)
	searchEndedLine(t, m, reused)
	enterOnEndedNeedy(t, m)
	keys := agentsview.RecordKeys([]workspace.HistoryRecord{reused, ours})
	row, ok := m.agents.CursorRow()
	if m.one.overlay == ovSearch || !ok || row.Key != keys[1] {
		t.Errorf("overlay %q, cursor on %q, want its own line %q, not the reused name's %q (notice %q)", m.one.overlay.name(), row.Key, keys[1], keys[0], m.notice)
	}
}

func TestSearchEnterOnAnEndedAgentWithNoLineOfItsConversationStays(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	searchEndedLine(t, m, workspace.HistoryRecord{Name: "needy", ProjectID: s.a.ID, Project: s.a.Name, Ended: time.Now(), HowItEnded: workspace.EndedFinished})
	searchEndedLine(t, m, workspace.HistoryRecord{Name: "needy", Conversation: "another-conversation", ProjectID: s.a.ID, Project: s.a.Name, Ended: time.Now(), HowItEnded: workspace.EndedFinished})
	enterOnEndedNeedy(t, m)
	if m.one.overlay != ovSearch || !strings.Contains(m.notice, "has ended") {
		t.Errorf("overlay %q, notice %q", m.one.overlay.name(), m.notice)
	}
	if m.recentOpen() {
		t.Errorf("Recent was left open")
	}
}

func TestSearchEnterOnAnEndedAgentGoesToTheLineOfItsEarlierConversation(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	searchEarlierConv(t, s, "needy", "needy-earlier")
	earlier := workspace.HistoryRecord{Name: "needy", Conversation: "needy-earlier", ProjectID: s.a.ID, Project: s.a.Name, Ended: time.Now(), HowItEnded: workspace.EndedFinished}
	searchEndedLine(t, m, earlier)
	enterOnEndedNeedy(t, m)
	keys := agentsview.RecordKeys([]workspace.HistoryRecord{earlier})
	row, ok := m.agents.CursorRow()
	if m.one.overlay == ovSearch || !ok || row.Key != keys[0] {
		t.Errorf("overlay %q, cursor on %q, want %q (notice %q)", m.one.overlay.name(), row.Key, keys[0], m.notice)
	}
}

func TestSearchEnterOnAnEndedAgentSkipsAnEarlierConversationAnotherAgentShares(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	searchEarlierConv(t, s, "needy", "shared-earlier")
	searchEarlierConv(t, s, "bg-one", "shared-earlier")
	searchEndedLine(t, m, workspace.HistoryRecord{Name: "bg-one", Conversation: "shared-earlier", ProjectID: s.a.ID, Project: s.a.Name, Ended: time.Now(), HowItEnded: workspace.EndedFinished})
	enterOnEndedNeedy(t, m)
	row, _ := m.agents.CursorRow()
	if m.one.overlay != ovSearch || !strings.Contains(m.notice, "has ended") || row.ProjectID == agentsview.RecentKey {
		t.Errorf("overlay %q, cursor on %q, notice %q: the other agent's line is not this one's", m.one.overlay.name(), row.Key, m.notice)
	}
	if m.recentOpen() {
		t.Errorf("Recent was left open")
	}
}

func TestSearchEnterOnAnEndedAgentSkipsALineOfItsConversationUnderAnotherName(t *testing.T) {
	s := newSearchScene(t, 120, 34)
	m := s.m
	searchEndedLine(t, m, workspace.HistoryRecord{Name: "ext", Conversation: searchConvNeedy, ProjectID: s.a.ID, Project: s.a.Name, Ended: time.Now(), HowItEnded: workspace.EndedFinished})
	enterOnEndedNeedy(t, m)
	row, _ := m.agents.CursorRow()
	if m.one.overlay != ovSearch || !strings.Contains(m.notice, "has ended") || row.ProjectID == agentsview.RecentKey {
		t.Errorf("overlay %q, cursor on %q, notice %q: a line of the same conversation under another name is not this agent's", m.one.overlay.name(), row.Key, m.notice)
	}
	if m.recentOpen() {
		t.Errorf("Recent was left open")
	}
}
