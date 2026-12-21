package agentsview

import (
	"testing"
	"time"
)

func TestAPaneProgramMovedIntoAnotherTmuxSessionGetsNoRecentLine(t *testing.T) {
	for _, runtime := range []string{"opencode", "grok", "codex"} {
		t.Run(runtime, func(t *testing.T) {
			s, _, alpha, _ := newState(t)
			born := time.Now().Add(-5 * time.Minute)
			before := []CodexPane{{Name: "mover", Created: born, Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: runtime, PaneID: "%41"}}
			after := []CodexPane{{Name: "host", Created: born.Add(time.Minute), Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: runtime, PaneID: "%41"}}
			poll := func(panes []CodexPane) {
				switch runtime {
				case "codex":
					pollPanes(t, s, panes, nil, nil)
				case "opencode":
					pollPanes(t, s, nil, panes, nil)
				default:
					pollPanes(t, s, nil, nil, panes)
				}
			}
			poll(before)
			poll(before)
			for range MissesToRemove + 2 {
				poll(after)
			}
			if got := historyByName(t, s); len(got) != 0 {
				t.Errorf("a pane moved into another tmux session wrote %+v", got)
			}
		})
	}
}
