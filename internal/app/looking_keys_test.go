package app

import (
	"strings"
	"testing"

	"github.com/michaelnkr808/arbor/internal/agentsview"
	"github.com/michaelnkr808/arbor/internal/common"
	"github.com/michaelnkr808/arbor/internal/keys"
	"github.com/michaelnkr808/arbor/internal/ui"
)

func TestARowArborIsStillLookingForSaysLookingOnTheListAndThePipeline(t *testing.T) {
	word, _ := oneStateOf(agentsview.Row{NodeID: "1.1", AgentRow: ui.AgentRow{Name: "bright-moss", State: agentsview.LookingWords, Dim: true}})
	if word != "checking" {
		t.Errorf("state word %q", word)
	}
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	n, _ := stoppedAgent(t, m)
	n.StoppedByRestart = false
	m.showViewRaw(common.ViewAgents)
	for _, l := range strings.Split(oneScreenText(m), "\n") {
		left, _, _ := strings.Cut(l, "││")
		if strings.Contains(left, "bright-moss") && (strings.Contains(left, "term") || !strings.Contains(left, "checking")) {
			t.Errorf("row %q", left)
		}
	}
}

func TestEveryKeyOnARowArborIsStillLookingForSaysSoAndDoesNothing(t *testing.T) {
	e := homeEnvAt(t, keys.DefaultSettings(), 160, 45)
	m := e.m
	n, starts := stoppedAgent(t, m)
	n.StoppedByRestart = false
	m.showViewRaw(common.ViewAgents)
	m.View()
	for i := 0; i < 20; i++ {
		if row, ok := m.agents.CursorRow(); ok && row.NodeID == n.ID {
			break
		}
		pressDrawn(m, "j")
	}
	if row, ok := m.agents.CursorRow(); !ok || row.NodeID != n.ID || row.State != agentsview.LookingWords {
		t.Fatalf("cursor on %+v", row)
	}
	for _, k := range []string{"enter", "w", "d", "b", "u", "P", "m", "r"} {
		m.notice = ""
		pressDrawn(m, k)
		if !strings.Contains(m.notice, "still looking for this agent") {
			t.Errorf("%s: notice %q", k, m.notice)
		}
		if m.agents.PromptOpen() || m.tv.ConfirmOpen() || m.agents.ReplyOpen() || m.one.overlay != ovNone {
			t.Errorf("%s opened something (overlay %v)", k, m.one.overlay)
		}
		if got := m.tree.Get(n.ID); got == nil || got.Paused || got.StoppedByRestart {
			t.Fatalf("%s acted on the record: %+v", k, got)
		}
	}
	if len(*starts) != 0 {
		t.Errorf("started %+v", *starts)
	}
}
