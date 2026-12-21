package app

import (
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestAGrokBuildRowIsRunningAndMarkedWithItsWord(t *testing.T) {
	r := agentsview.Row{Key: "grok:gk", TmuxName: "gk"}
	r.AgentRow = ui.AgentRow{Name: "gk", State: agentsview.OpenCodeRunning, Runtime: "grok"}
	if word, class := oneStateOf(r); word != "live" || class != ui.OneIdle {
		t.Errorf("state %q %v", word, class)
	}
	if mark, b := recordMarkOf(r), oneProgramOf(r); mark != "" || b.Mark != "✕" || b.Nick != "" {
		t.Errorf("mark %q, program mark %+v", mark, b)
	}
}
