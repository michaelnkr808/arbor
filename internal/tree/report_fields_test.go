package tree

import (
	"path/filepath"
	"testing"
)

func TestTheReportAStartGaveIsSavedAndAnOlderRecordHasNone(t *testing.T) {
	m := NewManager("root")
	n, err := m.AddAgentNode(RootID, "cx", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	n.ClaudeID, n.Kept, n.AgentRuntime = "cx", true, RuntimeCodex
	n.Process.TmuxSession = "cx"
	n.ResumeID, n.ResumeReported, n.ReportAs = "t-1", true, "name"
	o, err := m.AddAgentNode(RootID, "cy", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	o.ClaudeID, o.Kept, o.AgentRuntime, o.ReportOwn, o.ReportUnread = "cy", true, RuntimeCodex, true, true
	o.Process.TmuxSession = "cy"
	old, err := m.AddAgentNode(RootID, "cz", NodeAgent, "")
	if err != nil {
		t.Fatal(err)
	}
	old.ClaudeID, old.Kept, old.AgentRuntime, old.ResumeID = "cz", true, RuntimeCodex, "t-2"
	old.Process.TmuxSession = "cz"
	path := filepath.Join(t.TempDir(), "session.json")
	if err := Save(path, m.State()); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Nodes[n.ID]; got == nil || !got.ResumeReported || got.ReportAs != "name" || got.ReportOwn {
		t.Errorf("loaded %+v", got)
	}
	if got := loaded.Nodes[o.ID]; got == nil || !got.ReportOwn || !got.ReportUnread || got.ReportAs != "" {
		t.Errorf("own setting: %+v", got)
	}
	if got := loaded.Nodes[old.ID]; got == nil || got.ResumeReported || got.ReportAs != "" || got.ReportOwn || got.ResumeID != "t-2" {
		t.Errorf("older record: %+v", got)
	}
}
