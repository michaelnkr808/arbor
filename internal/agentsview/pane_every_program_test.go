package agentsview

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestPaneOfKnowsEveryProgramsAgent(t *testing.T) {
	m := &State{}
	m.agents.CodexPanes = []CodexPane{{Name: "same", Runtime: "codex", PaneID: "%1"}}
	m.agents.OpenCodePanes = []CodexPane{{Name: "same", Runtime: "opencode", PaneID: "%2"}}
	want := map[string]string{programs.IDCodex: "%1", programs.IDOpenCode: "%2"}
	for i, id := range []string{programs.IDGrok, programs.IDAntigravity, programs.IDMuse} {
		want[id] = "%" + string(rune('3'+i))
		m.agents.BasicPanes = append(m.agents.BasicPanes, CodexPane{Name: "same", Runtime: programs.ByID(id).Runtime, PaneID: want[id]})
	}
	for _, k := range programs.All() {
		if k.IsClaudeCode() {
			continue
		}
		if got := m.paneOf(Row{Key: k.RowKey("same"), TmuxName: "same"}); got != want[k.ID] {
			t.Errorf("%s: pane %q, want %q", k.Name, got, want[k.ID])
		}
		if got := m.paneOf(Row{Key: k.RowKey("gone"), TmuxName: "gone"}); got != "" {
			t.Errorf("%s: an agent that is not listed has pane %q", k.Name, got)
		}
	}
	if got := m.paneOf(Row{Key: "unknown:same", TmuxName: "same"}); got != "" {
		t.Errorf("a program Arbor doesn't know: %q", got)
	}
}
