package agentsview

import (
	"testing"
	"time"

	"github.com/michaelnkr808/arbor/internal/programs"
)

func TestARowReadBeforeItsRestartIsRecordedShowsTheModelItRunsOn(t *testing.T) {
	began := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for name, first := range map[string]string{"its prompt is drawn": "Quince OpenCode", "its prompt is not drawn yet": ""} {
		t.Run(name, func(t *testing.T) {
			s, _, alpha, _ := newState(t)
			k := programs.ByID(programs.IDOpenCode)
			read := func(pane string, proc int, screen string, after time.Duration) string {
				t.Helper()
				p := CodexPane{Name: "lit", PaneID: pane, Path: alpha.Path, ProjectID: alpha.ID, ProjectName: alpha.Name, Found: true, Runtime: k.Runtime, proc: proc, Created: began, Model: screen}
				return s.modelAfter(t, k, p, "", time.Time{}, began.Add(after))
			}
			s.agents.Started = map[string]StartedAgent{"lit": {At: began, Model: "opencode/pear"}}
			read("%7", 70, "Pear OpenCode", time.Second)
			read("%7", 70, "Quince OpenCode", 2*time.Second)
			read("%8", 80, first, 3*time.Second)
			s.agents.Started["lit"] = StartedAgent{At: began, Model: "opencode/quince"}
			for i, c := range []struct{ screen, want, picked string }{
				{"Quince OpenCode", "opencode/quince", ""},
				{"Quince OpenCode", "opencode/quince", ""},
				{"Plum OpenCode", "Plum OpenCode", "Plum OpenCode"},
				{"Quince OpenCode", "opencode/quince", ""},
			} {
				if got := read("%8", 80, c.screen, time.Duration(4+i)*time.Second); got != c.want {
					t.Errorf("read %d after the restart: the row says %q, want %q", i, got, c.want)
				}
				if got, _, _ := s.pickedOnScreen(k.RowKey("lit")); got != c.picked {
					t.Errorf("read %d: the record is given %q, want %q", i, got, c.picked)
				}
			}
		})
	}
}
