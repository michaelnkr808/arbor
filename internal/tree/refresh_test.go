package tree

import "testing"

// The conversations a :refresh left behind are saved with the agent's link
// and come back on load, so the old one can still be resumed by hand.
func TestPrevResumeIDsSurviveSaveAndLoad(t *testing.T) {
	m := NewManager("Root")
	n, err := m.AddAgentNode(RootID, "boss", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.Process.TmuxSession, n.Process.TmuxPane, n.Process.TmuxPID = "term-a", true, "boss", "%2", 6316
	n.ResumeID, n.PrevResumeIDs = "conv-new", []string{"conv-1", "conv-2"}
	got := saveAndLoad(t, m).Nodes[n.ID]
	if len(got.PrevResumeIDs) != 2 || got.PrevResumeIDs[0] != "conv-1" || got.PrevResumeIDs[1] != "conv-2" || got.ResumeID != "conv-new" {
		t.Errorf("loaded %+v", got)
	}
	// None: nothing is written for it.
	n.PrevResumeIDs = nil
	if got := saveAndLoad(t, m).Nodes[n.ID]; len(got.PrevResumeIDs) != 0 {
		t.Errorf("loaded %v", got.PrevResumeIDs)
	}
}
