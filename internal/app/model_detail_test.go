package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/programs"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestTheRightPaneNamesTheFullModelOfEveryRowThatHasOne(t *testing.T) {
	for _, key := range []string{programs.ClaudeKey("a"), programs.CodexKey("b")} {
		r := agentsview.Row{Key: key, ShownModel: "claude-opus-5-5"}
		r.AgentRow = ui.AgentRow{Name: "lead"}
		if d := modelOnly(r); d == nil || d.Model != "claude-opus-5-5" || d.Name != "lead" {
			t.Errorf("%s: %+v", key, d)
		}
		r.ShownModel = ""
		if d := modelOnly(r); d != nil {
			t.Errorf("%s with no model: %+v", key, d)
		}
	}
}
