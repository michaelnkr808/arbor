package pipeline

import "testing"

func TestRunningWorkersCountAsWorking(t *testing.T) {
	f := StatusFacts{
		Now:      statusNow,
		Projects: []Project{{ID: "p1", Name: "web"}},
		Open:     map[string]bool{"boss": true},
		Agents: []TeamAgent{
			{Key: "boss", ProjectID: "p1", Name: "boss", Role: RoleLead, Word: "idle"},
			{Key: "w1", ProjectID: "p1", Name: "w1", Role: RoleWorker, OwnerKey: "boss", Running: true},
			{Key: "w2", ProjectID: "p1", Name: "w2", Role: RoleWorker, OwnerKey: "boss"},
		},
	}
	s := BuildStatus(f)
	if s.Working != 1 || s.Idle != 2 {
		t.Errorf("doing now: %d working, %d idle; want 1 and 2", s.Working, s.Idle)
	}
	for _, r := range s.Rows {
		switch r.Kind {
		case RowProject:
			if r.Working != 1 {
				t.Errorf("the heading counts %d working", r.Working)
			}
		case RowWorkers:
			if r.Working != 1 {
				t.Errorf("the workers line counts %d working", r.Working)
			}
		case RowYou, RowAgent:
		}
	}
}
