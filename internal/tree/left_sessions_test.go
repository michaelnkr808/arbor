package tree

import (
	"slices"
	"testing"
)

func TestTheSessionsAnAgentLeftSurviveSaveAndLoad(t *testing.T) {
	m := NewManager("Root")
	n, err := m.AddAgentNode(RootID, "boss", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.ResumeID, n.LeftResumeIDs = "term-a", true, "conv-new", []string{"conv-1"}
	if got := saveAndLoad(t, m).Nodes[n.ID]; !slices.Equal(got.LeftResumeIDs, []string{"conv-1"}) {
		t.Errorf("loaded %v", got.LeftResumeIDs)
	}
}
